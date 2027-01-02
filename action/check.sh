#!/bin/sh
# Judges the tests of a change request. Run by action.yml in a checkout of the
# head of the change request, with its full history:
#
#   sh <where the action is>/action/check.sh
#
# That checkout is the change's own, so no rule may come from a file in it. The
# script reads its rules only from its own directory, by absolute path.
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
#   GITHUB_TOKEN                            only ever used to read. The code of
#                                           the change may get at it, so it must
#                                           be the job's own read-only token
# From action.yml itself, never from the workflow:
#   EULERCHECKER_RELEASES_SERVER            where this project's releases are.
#                                           The program is fetched from there,
#                                           wherever the job runs
# From GitHub Actions:
#   GITHUB_EVENT_NAME GITHUB_EVENT_PATH GITHUB_REPOSITORY GITHUB_API_URL
#   GITHUB_GRAPHQL_URL GITHUB_STEP_SUMMARY RUNNER_TEMP
#
# It needs git, curl, jq, and sha256sum or shasum.

set -eu

# What a process was started with stays readable in its environment, whatever it
# unsets later. So the script starts itself again without the token and reads it
# from an open file. This does not hide the token from code that sets out to
# find it; README.md says so.
if [ "${1:-}" != --token-on-3 ]; then
	unset token
	token=${GITHUB_TOKEN:-}
	unset GITHUB_TOKEN GH_TOKEN
	exec 3<<-END
		$token
	END
	exec sh "$0" --token-on-3
fi
IFS= read -r token <&3 || token=''
exec 3<&-

here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
source=eulerline/eulerchecker
config=.eulerline/eulerchecker.json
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

command -v jq >/dev/null || {
	echo '::error title=Eulerchecker::No verdict: jq is missing on this runner.'
	exit 1
}

# jq also loads definitions nobody asked for: .jq or jq/main.jq in HOME, and in
# the working directory if HOME is empty. Without HOME it looks for none. An
# include or import would be looked up in the working directory first, whatever
# -L says, so no program here has one.
jq() {
	(
		unset HOME
		exec jq "$@"
	)
}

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

# ask reads one answer of the platform into a file, and its headers beside it.
# The rest of its arguments are curl's. The token is not put on a command line.
# As for the download, curl reads no settings file, which could send the request
# and the token elsewhere: -q has to come first. -K - still reads the header.
ask() {
	answer=$1
	shift
	printf 'header = "Authorization: Bearer %s"\n' "$token" |
		curl -q -K - -fsS --proto "=${GITHUB_API_URL%%:*}" --retry 2 --max-time 60 \
			-H 'Accept: application/vnd.github+json' -H 'X-GitHub-Api-Version: 2022-11-28' \
			-D "$work/headers" -o "$answer" "$@"
}

# get asks for an address. The token goes only to the platform's own.
get() {
	case $1 in
	"$GITHUB_API_URL"/*) ask "$2" "$1" ;;
	*) return 1 ;;
	esac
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
# newest first. An entry that does not say which branch it is about could be one
# that is missing here, so the record then counts as unreadable.
activity() {
	ref=refs/heads/$2
	list "$GITHUB_API_URL/repos/$1/activity?per_page=100&ref=$(encode "$ref")" "$work/activity" "${4:-}" || return 1
	jq -e --arg ref "$ref" 'if all(.[]; .ref | type == "string") then map(select(.ref == $ref))
		else error("an entry names no branch") end' "$work/activity" >"$3" 2>/dev/null
}

encode() {
	jq -rn --arg v "$1" '$v | @uri'
}

# is_id tells whether a text is a full commit id, and not a name that git would
# look up, or nothing at all.
is_id() {
	case $1 in
	*[!0-9a-f]*) return 1 ;;
	esac
	[ "${#1}" -eq "${#head}" ]
}

# is_none tells whether an id is the one the platform gives for no commit, as
# before a branch is created.
is_none() {
	case $1 in
	*[!0]*) return 1 ;;
	esac
	is_id "$1"
}

# config_at prints which content the configuration has at a commit, and nothing
# if it has none.
config_at() {
	git ls-tree --full-tree "$1" -- "$config"
}

# start_of prints the commit the change starts from when its base branch is at
# the given commit: where the history of the head leaves that of the base. There
# can be more than one. A commit the checkout does not hold is looked up on the
# platform.
start_of() {
	is_id "$1" || return 1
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
	is_id "$1" && git merge-base --is-ancestor "$1" "$start" 2>/dev/null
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
		# The record is whole when its oldest push created the branch, or started
		# from a commit of the base. A newer push that did so ends nothing: the
		# branch may have held the same commits before.
		why='the record of the pushes does not go back to the start of the change'
		oldest=$(jq -er '.[-1].before | strings' "$work/all_pushes") || return 1
		is_none "$oldest" || in_base "$oldest" || return 1
		why='the record of the change request cannot be read'
		jq -r 'map(.after | strings) | unique[]' "$work/all_pushes" >"$work/pushed" || return 1
		while read -r commit; do
			if in_base "$commit"; then echo "$commit"; fi
		done <"$work/pushed" >"$work/based"
		jq -n --slurpfile pull "$work/pull" --slurpfile events "$work/events" --slurpfile commits "$work/commits" \
			--slurpfile pushes "$work/all_pushes" --rawfile based "$work/based" \
			'{pull: $pull[0], events: $events[0], commits: $commits[0], pushes: $pushes[0], based: ($based | split("\n"))}' \
			>"$work/whole_record" || return 1
		mv "$work/whole_record" "$work/record"
	fi
	why='the record of the change request cannot be read'
	jq --arg label "$1" "$record_rules$newline$mark_rules" "$work/record" >"$work/mark" || return 1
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

	# Anyone with write access can rename a label. Whichever name the record then
	# gives for an old mark, it may be that of a label applied for another reason.
	# So a label that was edited since does not count, whatever was edited.
	why='whether the label was renamed after it was applied cannot be established'
	jq -n --arg repo "$GITHUB_REPOSITORY" --argjson number "$number" '{
		query: "query($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) { pullRequest(number: $number) { labels(first: 100) { nodes { name updatedAt } } } } }",
		variables: ($repo | split("/") | {owner: .[0], name: .[1], number: $number})}' >"$work/query" || return 1
	ask "$work/labels" --data-binary "@$work/query" "${GITHUB_GRAPHQL_URL:-}" || return 1
	edited=$(jq -er --arg label "$1" --arg at "$set_at" "$record_rules"'
		if .errors then error("not answered") else .data.repository.pullRequest.labels.nodes end
		| map(select((.name | ascii_downcase) == ($label | ascii_downcase)))
		| if length != 1 or (.[0].updatedAt | is_time | not) then error("not said")
		elif .[0].updatedAt < $at then "before" else "since" end' "$work/labels" 2>/dev/null) || return 1
	why='the label was edited after it was applied, or at the same moment, so it may have had another name'
	[ "$edited" = before ] || return 1

	# What the change starts from can also move without an event on the change
	# request, for example when some of its commits are pushed to the base.
	why='whether the base branch was rewritten after it was applied cannot be established'
	activity "$GITHUB_REPOSITORY" "$base_ref" "$work/base_activity" "$set_at" || return 1
	# The record must reach from the tip back to before the mark without a gap.
	began=$(jq -er --arg at "$set_at" --arg tip "$tip" "$record_rules"'
		if unbroken | not then error("a gap, or nothing recorded")
		elif .[0].after != $tip then error("the record is behind")
		elif .[-1].timestamp >= $at then error("it does not go back far enough")
		else map(select(.timestamp >= $at)) end
		| if length == 0 then $tip
		elif any(.[]; .activity_type | IN("force_push", "branch_creation", "branch_deletion")) then "rewritten"
		elif all(.[]; .activity_type | IN("push", "pr_merge", "merge_queue_merge")) then .[-1].before
		else error("an update of an unknown kind") end' "$work/base_activity" 2>/dev/null) || return 1
	if [ "$began" != "$tip" ]; then
		if [ "$began" != rewritten ]; then
			began=$(start_of "$began") || return 1
		fi
		why='the change has started from another commit since it was applied'
		[ "$began" = "$start" ] || return 1
	fi
}

{
	record_rules=$(cat "$here/record.jq") && mark_rules=$(cat "$here/mark.jq")
} || fail 'The rules of the check cannot be read.'
for tool in git curl; do
	command -v "$tool" >/dev/null || fail "$tool is missing on this runner."
done
for name in GITHUB_EVENT_PATH GITHUB_REPOSITORY GITHUB_API_URL EULERCHECKER_RELEASES_SERVER; do
	eval "value=\${$name:-}"
	# shellcheck disable=SC2154 # set by the line above
	[ -n "$value" ] || fail "$name is not set."
done
[ -n "$token" ] || fail 'GITHUB_TOKEN is not set.'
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

{ is_id "$tip" && git cat-file -e "$tip^{commit}" 2>/dev/null; } ||
	fail "The checkout does not hold $tip, the current tip of $base_ref. Check out with fetch-depth: 0. If $base_ref gained a commit after the checkout, repeat this run."
start=$(start_of "$tip") || fail "The commit the change starts from on $base_ref cannot be worked out."
case $start in
*"$newline"*) fail "The change starts from more than one commit of $base_ref. Merge $base_ref into it, so that one is left." ;;
esac
# The base commit in the event may be older than the tip. The run judges against
# the tip all the same. A base commit that is neither the tip nor before it ends
# the run. The checkout holds the tip with its whole history, so a commit that it
# does not hold is not before the tip.
{ is_id "$event_base" && git merge-base --is-ancestor "$event_base" "$tip" 2>/dev/null; } ||
	fail "It cannot be shown that the base branch $base_ref still holds $event_base, the base commit this run was started for. It may have been rewritten, so that the change now starts from another commit of it. $again"

# The program reads its configuration from the commit the change starts from.
# Whoever makes the change chooses that commit by choosing where to branch, so an
# older configuration must not decide.
{
	config_then=$(config_at "$start") && config_now=$(config_at "$tip")
} || fail "The configuration of $base_ref, $config, cannot be read."
[ "$config_then" = "$config_now" ] ||
	fail "The configuration $config at $start, where the change starts, is not the one $base_ref has now. Merge $base_ref into the change request, so that it is judged by the current one."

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
from=$EULERCHECKER_RELEASES_SERVER/$source/releases/download/v$version
for asset in "$program" checksums.txt; do
	# -q, which has to come first, keeps curl from reading a settings file,
	# which could send the request elsewhere.
	curl -q -fsSL --proto "=${from%%:*}" --proto-redir "=${from%%:*}" \
		--retry 2 --max-time 300 -o "$work/$asset" "$from/$asset" ||
		fail "$asset of version $version cannot be fetched from $from/$asset."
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
# Nothing is asked of the platform from here on.
unset token
(
	# What runs here is code of the change: it is not handed the files that steer
	# the workflow.
	unset GITHUB_ENV GITHUB_PATH GITHUB_OUTPUT GITHUB_STATE GITHUB_STEP_SUMMARY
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
