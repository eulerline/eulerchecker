#!/bin/sh
# Judges the tests of a change request. Run by action.yml in a checkout of the
# head of the change request, with its full history:
#
#   sh action/check.sh
#
# It fetches one exact version of the program, runs it only if it matches its
# published checksum, and exits 0 only for the results falsified and exempt.
# Everything it needs to know about the change request it reads from GitHub,
# now: the event that started the run may be old. The program itself never
# reads GitHub; it gets what it needs as flags.
#
# From the workflow, through action.yml:
#   EULERCHECKER_VERSION                    the version, without the "v"
#   EULERCHECKER_NO_BEHAVIOUR_CHANGE_LABEL  the labels that mark an exemption;
#   EULERCHECKER_TESTS_ONLY_LABEL           empty or unset turns one off
#   GITHUB_TOKEN                            only ever used to read
# From GitHub Actions:
#   GITHUB_EVENT_NAME GITHUB_EVENT_PATH GITHUB_REPOSITORY GITHUB_API_URL
#   GITHUB_SERVER_URL GITHUB_STEP_SUMMARY RUNNER_TEMP
#
# It needs git, curl, jq, and sha256sum or shasum.

set -eu

here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
source=eulerline/eulerchecker
again='It takes a new event to judge it, for example a new commit or a label set or taken away. Repeating this run does not help.'
newline='
'

# clean keeps text from the change on one line. md also makes it plain text in
# Markdown.
text='def clean: tostring | gsub("[[:cntrl:]]"; "?");
def md: clean | gsub("(?<c>[!-,:-@\\[-`{-~])"; "\\\(.c)");'

work=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/eulerchecker.XXXXXX")
trap 'rm -rf -- "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

summarize() {
	[ -z "${GITHUB_STEP_SUMMARY:-}" ] || cat >>"$GITHUB_STEP_SUMMARY"
}

# fail ends the run without a verdict, which is never a pass.
fail() {
	printf '::error title=Eulerchecker::No verdict: %s\n' "$1"
	{
		printf '## Eulerchecker: no verdict\n\n'
		jq -rn --arg why "$1" "$text"' $why | md' || echo 'The log says why.'
	} | summarize
	exit 1
}

# get reads one answer of the platform into a file, and its headers beside it.
# The token goes only to the platform's own address, and is not put on a
# command line.
get() {
	case $1 in
	"$GITHUB_API_URL"/*) ;;
	*) return 1 ;;
	esac
	printf 'header = "Authorization: Bearer %s"\n' "$GITHUB_TOKEN" |
		curl -K - -fsS --proto "=${GITHUB_API_URL%%:*}" --retry 2 --max-time 60 \
			-H 'Accept: application/vnd.github+json' -H 'X-GitHub-Api-Version: 2022-11-28' \
			-D "$work/headers" -o "$2" "$1"
}

# list reads a list of the platform into a file, all pages of it. Given a time,
# it stops at the page that reaches back to before it.
list() {
	next=$repo/$1
	case $1 in https:* | http:*) next=$1 ;; esac
	pages=0
	: >"$work/pages"
	while [ -n "$next" ]; do
		pages=$((pages + 1))
		[ "$pages" -le 50 ] || return 1
		get "$next" "$work/page" || return 1
		jq -e 'type == "array"' "$work/page" >/dev/null || return 1
		cat "$work/page" >>"$work/pages"
		if [ -n "${3:-}" ] && jq -e --arg t "$3" 'any(.[]; .timestamp < $t)' "$work/page" >/dev/null; then
			break
		fi
		next=$(tr -d '\r' <"$work/headers" |
			sed -n 's/^[Ll][Ii][Nn][Kk]:.*<\([^<>]*\)>; *rel="next".*/\1/p' | tail -n 1)
	done
	jq -s 'add // []' "$work/pages" >"$2"
}

# activity reads what the platform recorded for one branch of a repository,
# newest first.
activity() {
	ref=refs/heads/$2
	list "$GITHUB_API_URL/repos/$1/activity?per_page=100&ref=$(encode "$ref")" "$work/activity" "${4:-}" || return 1
	jq --arg ref "$ref" 'map(select(.ref == $ref))' "$work/activity" >"$3"
}

encode() {
	jq -rn --arg v "$1" '$v | @uri'
}

# start_of prints the commit the change starts from when its base branch is at
# the given commit: where the history of the head leaves that of the base. There
# can be more than one. A commit the checkout does not hold is looked up on the
# platform.
start_of() {
	if git cat-file -e "$1^{commit}" 2>/dev/null; then
		git merge-base --all "$1" "$head"
	else
		get "$repo/compare/$1...$head?per_page=1" "$work/compare" &&
			jq -er '.merge_base_commit.sha | strings' "$work/compare"
	fi
}

# in_base tells whether a commit is one the change starts from or something
# before it, and so no part of the change.
in_base() {
	git merge-base --is-ancestor "$1" "$start" 2>/dev/null
}

# consider passes on an exemption if its label is on the change request and
# counts. Otherwise the tests are judged as if there were no label.
consider() {
	[ -n "$1" ] && [ -z "$exempt" ] || return 0
	jq -e --arg label "$1" 'any(.labels[]; (.name | ascii_downcase) == ($label | ascii_downcase))' \
		"$work/pull" >/dev/null || return 0
	why=''
	if counts "$1"; then
		exempt=$2
		note="The label \"$1\", set by $login, counts as an exemption: $2."
	else
		note="The label \"$1\" does not count as an exemption: ${why:-it cannot be checked}."
	fi
	jq -rn --arg note "$note" "$text"' $note | clean' | tee -a "$work/notes"
}

# counts tells whether a label was set by a person who may maintain the
# repository and did not work on the change, for the current base and head. If
# not, or if it cannot tell, why says so.
counts() {
	if [ ! -f "$work/record" ]; then
		why='the record of the change request cannot be read'
		list "issues/$number/events?per_page=100" "$work/events" || return 1
		list "pulls/$number/commits?per_page=100" "$work/commits" || return 1
		why='the record of the pushes cannot be read'
		head_repo=$(jq -er '.head.repo.full_name | strings' "$work/pull") || return 1
		head_ref=$(jq -er '.head.ref | strings' "$work/pull") || return 1
		activity "$head_repo" "$head_ref" "$work/all_pushes" || return 1
		# The pushes that brought the change are those since the branch was
		# created, or last held nothing but commits of the base.
		jq -r '.[].before' "$work/all_pushes" >"$work/befores"
		pushes=0
		whole=''
		while read -r before; do
			pushes=$((pushes + 1))
			case $before in
			*[!0]*) in_base "$before" || continue ;;
			esac
			whole=yes
			break
		done <"$work/befores"
		why='the record of the pushes does not go back to the start of the change'
		[ -n "$whole" ] || return 1
		why='the record of the change request cannot be read'
		jq -n --argjson pushes "$pushes" --slurpfile pull "$work/pull" --slurpfile events "$work/events" \
			--slurpfile commits "$work/commits" --slurpfile all "$work/all_pushes" \
			'{pull: $pull[0], events: $events[0], commits: $commits[0], pushes: $all[0][:$pushes]}' \
			>"$work/whole_record" || return 1
		mv "$work/whole_record" "$work/record"
	fi
	why='the record of the change request cannot be read'
	jq --arg label "$1" -f "$here/mark.jq" "$work/record" >"$work/mark" || return 1
	why=$(jq -r '.why // empty' "$work/mark")
	[ -z "$why" ] || return 1

	why='the platform does not say who applied it'
	login=$(jq -er '.login | strings' "$work/mark") || return 1
	set_at=$(jq -er '.at | strings' "$work/mark") || return 1
	why="whether $login may maintain the repository cannot be read"
	get "$repo/collaborators/$(encode "$login")/permission" "$work/permission" || return 1
	why="$login may not maintain the repository"
	jq -e '.role_name == "admin" or .role_name == "maintain" or .permission == "admin"' \
		"$work/permission" >/dev/null || return 1

	# What the change starts from can also move without an event on the change
	# request, for example when some of its commits are pushed to the base.
	why='whether the base branch was rewritten after it was applied cannot be established'
	activity "$GITHUB_REPOSITORY" "$base_ref" "$work/base_activity" "$set_at" || return 1
	began=$(jq -er --arg at "$set_at" --arg tip "$tip" '
		if length > 0 and .[0].after != $tip then error("the record is behind")
		elif all(.[]; .timestamp | type == "string" and endswith("Z")) | not then error("no time")
		else map(select(.timestamp >= $at)) end
		| if length == 0 then $tip
		elif any(.[]; .activity_type | IN("force_push", "branch_creation", "branch_deletion")) then "rewritten"
		else .[-1].before | strings end' "$work/base_activity" 2>/dev/null) || return 1
	if [ "$began" != "$tip" ]; then
		if [ "$began" != rewritten ]; then
			began=$(start_of "$began") || return 1
		fi
		why='the change has started from another commit since it was applied'
		[ "$began" = "$start" ] || return 1
	fi
}

command -v jq >/dev/null || {
	echo '::error title=Eulerchecker::No verdict: jq is missing on this runner.'
	exit 1
}
for tool in git curl; do
	command -v "$tool" >/dev/null || fail "$tool is missing on this runner."
done
for name in GITHUB_EVENT_PATH GITHUB_REPOSITORY GITHUB_API_URL GITHUB_SERVER_URL GITHUB_TOKEN; do
	eval "value=\${$name:-}"
	# shellcheck disable=SC2154 # set by the line above
	[ -n "$value" ] || fail "$name is not set."
done
repo=$GITHUB_API_URL/repos/$GITHUB_REPOSITORY

version=${EULERCHECKER_VERSION:-}
case $version in
*[!0-9A-Za-z.-]*) version='' ;;
esac
echo "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?' ||
	fail 'The input "version" must be an exact published version without the "v", for example 1.2.3.'

# What the run was started for, and what is there now.

[ "${GITHUB_EVENT_NAME:-}" = pull_request ] ||
	fail 'This check judges change requests and runs only on the pull_request event.'
{
	number=$(jq -er '.pull_request.number | numbers' "$GITHUB_EVENT_PATH") &&
		event_head=$(jq -er '.pull_request.head.sha | strings' "$GITHUB_EVENT_PATH") &&
		event_base=$(jq -er '.pull_request.base.sha | strings' "$GITHUB_EVENT_PATH") &&
		event_base_ref=$(jq -er '.pull_request.base.ref | strings' "$GITHUB_EVENT_PATH")
} || fail 'The event does not say which base and head this run was started for.'

{
	get "$repo/pulls/$number" "$work/pull" &&
		head=$(jq -er '.head.sha | strings' "$work/pull") &&
		base_ref=$(jq -er '.base.ref | strings' "$work/pull")
} || fail 'The current base and head of the change request cannot be read.'

[ "$head" = "$event_head" ] ||
	fail "The head of the change request is now $head, and this run was started for $event_head. $again"
[ "$base_ref" = "$event_base_ref" ] ||
	fail "The change request is now pointed at the base branch $base_ref, and this run was started for $event_base_ref. $again"

checkout=$(git rev-parse --verify HEAD) || fail 'This is not a checkout of the change request.'
[ "$checkout" = "$head" ] ||
	fail "The checkout is at $checkout and the head of the change request is $head. Check out the head itself, not its merge with the base: ref: \${{ github.event.pull_request.head.sha }}"
[ "$(git rev-parse --is-shallow-repository)" = false ] ||
	fail 'The checkout does not hold the full history. Check out with fetch-depth: 0.'

{
	get "$repo/branches/$(encode "$base_ref" | sed 's|%2F|/|g')" "$work/branch" &&
		protected=$(jq -r '.protected | booleans' "$work/branch") && [ -n "$protected" ] &&
		tip=$(jq -er '.commit.sha | strings' "$work/branch")
} || fail "Whether the base branch $base_ref is protected cannot be read."
[ "$protected" = true ] ||
	fail "The base branch $base_ref is not protected. The base says how tests are run, so whoever can push to it freely decides what passes. Protect it, or point the change request at a protected branch."

{
	start=$(start_of "$tip") && event_start=$(start_of "$event_base")
} || fail "The commit the change starts from on $base_ref cannot be worked out."
case $start in
*"$newline"*) fail "The change starts from more than one commit of $base_ref. Merge $base_ref into it, so that one is left." ;;
esac
[ "$start" = "$event_start" ] ||
	fail "The change now starts from another commit of $base_ref than when this run was started. $again"

# The program of exactly this version, run only if it is what was published.

case $(uname -s) in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail 'There is no program for this operating system. Linux and macOS are supported.' ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail 'There is no program for this processor. amd64 and arm64 are supported.' ;;
esac
program=eulerchecker_${os}_$arch
for asset in "$program" checksums.txt; do
	curl -fsSL --proto "=${GITHUB_SERVER_URL%%:*}" --proto-redir "=${GITHUB_SERVER_URL%%:*}" \
		--retry 2 --max-time 300 -o "$work/$asset" \
		"$GITHUB_SERVER_URL/$source/releases/download/v$version/$asset" ||
		fail "$asset of version $version cannot be fetched."
done
published=$(awk -v name="$program" '$2 == name || $2 == "*" name { print $1 }' "$work/checksums.txt")
[ -n "$published" ] || fail "Version $version has no published checksum for $program, so it was not run."
if command -v sha256sum >/dev/null; then
	sum=$(sha256sum <"$work/$program")
else
	sum=$(shasum -a 256 <"$work/$program")
fi || fail 'The checksum of the program cannot be worked out, so it was not run.'
sum=${sum%% *}
[ "$sum" = "$published" ] ||
	fail "$program of version $version does not match its published checksum, so it was not run."
chmod +x "$work/$program"

# The verdict.

exempt=''
: >"$work/notes"
consider "${EULERCHECKER_NO_BEHAVIOUR_CHANGE_LABEL:-}" no-behaviour-change
consider "${EULERCHECKER_TESTS_ONLY_LABEL:-}" tests-only

set -- --base "$start" --head "$head" --changed-tests
[ -z "$exempt" ] || set -- "$@" --exempt "$exempt"

# What the tests print must not be taken for workflow commands.
pause=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$pause"
code=0
(
	# The tests are the change's own code: they get neither the token nor the
	# files that steer the workflow.
	unset GITHUB_TOKEN GH_TOKEN GITHUB_ENV GITHUB_PATH GITHUB_OUTPUT GITHUB_STATE GITHUB_STEP_SUMMARY
	exec "$work/$program" "$@"
) </dev/null >"$work/verdict" || code=$?

answered=''
case $code in
0 | 3 | 65)
	# An answer is one whole document that says what the exit code says, about
	# the commits that were asked about.
	if jq -es --arg code "$code" --arg base "$start" --arg head "$head" '
		length == 1 and (.[0]
		| .schema == "eulerline/eulerchecker/verdict/v1"
		and (.result | IN({"0": ["falsified", "exempt"], "3": ["not_falsified"], "65": ["cannot_falsify"]}[$code][]))
		and (.data.tests | type == "array")
		and ($code == "65" or (.data.base == $base and .data.head == $head)))' "$work/verdict" >/dev/null 2>&1; then
		answered=yes
		jq -r "$text"' .data.tests[] | "- \(.path | clean): \(.verdict) (\(.reason_code))"' "$work/verdict"
		{
			jq -r --arg ref "$base_ref" --arg base "$start" --arg head "$head" "$text"'
				"## Eulerchecker: \(.result | gsub("_"; " "))", "",
				(.reason | md), "",
				"Head \($head), judged against the base branch \($ref | md) from commit \($base).", "",
				if (.data.tests | length) > 0 then
					"| Test | Verdict | Reason |", "|---|---|---|",
					(.data.tests[] | "| \(.path | md) | \(.verdict | md) | \(.reason_code | md) |")
				else "No test was judged: \(.data.reason_code | md)." end, ""' "$work/verdict"
			jq -rR "$text"' md + "\n"' "$work/notes"
		} | summarize
	fi
	;;
esac
echo "::$pause::"

case $code in
0 | 3 | 65) [ -n "$answered" ] || fail "The program ended with exit code $code and no readable answer." ;;
64) fail 'The program does not accept its configuration on the base branch, or its flags. The log says why.' ;;
75) fail 'Another run is working in this checkout.' ;;
*) fail "The program ended without an answer, with exit code $code." ;;
esac
case $code in
3) echo '::error title=Eulerchecker::Not falsified: at least one test passes without the change, so it proves nothing about it. The job summary names each test.' ;;
65) echo '::error title=Eulerchecker::Cannot falsify: the question could not be answered for every test of the change, which is never a pass. The job summary says why.' ;;
esac
exit "$code"
