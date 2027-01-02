# Decides whether a label on a change request counts as an exemption mark, from
# the platform's own record. Whether the person may maintain the repository,
# and whether the change still starts from the same commit, check.sh asks
# afterwards.
#
#   $label  the name of the label
#   input   {pull, events, commits, pushes, based}: the change request, its
#           events, its commits, every push to its branch, newest first, and
#           which of the commits pushed are in the base
#   output  {at, login} when everything here holds, otherwise {why}
#
# What cannot be established does not count, so anything missing ends in {why}.
#
# check.sh puts the text of record.jq in front of this one. It is not included
# by name: jq would look for it in the change first.

def need(condition; $why): if condition then . else error($why) end;
def is_id: type == "number";

. as $in
| .pull.head.sha as $head
| ($label | ascii_downcase) as $name
| try (
    ([.events[]
      | select(.event == "labeled" or .event == "unlabeled")
      | select((.label.name // "" | ascii_downcase) == $name)]
     | sort_by(.created_at, .id) | last) as $mark
    | need($mark.event == "labeled"; "the platform has no record of who applied it")
    | $mark.actor.id as $by
    | $mark.created_at as $at
    | need(($by | is_id) and ($at | is_time); "the platform does not say who applied it, or when")
    | need($mark.actor.type == "User"; "it was not applied by a person")
    | need(($mark | has("performed_via_github_app")) and $mark.performed_via_github_app == null;
        "it was applied through an app, or that cannot be ruled out")

    | need(.pull.user.id | is_id; "the platform does not say who opened the change request")
    | need(.pull.user.id != $by; "the person who applied it opened the change request")

    # The platform lists at most 250 commits of a change request.
    | need((.commits | length) == .pull.commits and any(.commits[]; .sha == $head);
        "the platform does not list every commit of the change request")
    | need(all(.commits[]; .author.id | is_id);
        "a commit in the change request has an author without an account on the platform, so who worked on it cannot be established")
    | need(all(.commits[]; .author.id != $by); "the person who applied it authored a commit in the change request")

    | need((.pushes | unbroken) and .pushes[0].after == $head and all(.pushes[]; .actor.id | is_id);
        "the platform's record does not say who pushed every commit, and when")
    # Every push counts, also one from before the branch was reset or deleted:
    # its commits may have come back in a later push by someone else. Only a
    # push that left nothing but commits of the base, or no branch, brought none.
    | need(all(.pushes[] | select(.actor.id == $by) | .after; . as $after
          | test("^0+$") or any($in.based[]; . == $after));
        "the person who applied it pushed to the branch of the change request")
    | need(all(.pushes[]; .timestamp < $at); "commits were pushed after it was applied, or at the same moment")

    | need(all(.events[] | select(.event | test("^(base_ref_|automatic_base_change_)")); (.created_at | is_time) and .created_at < $at);
        "the base branch was changed or rewritten after it was applied, or at the same moment")
    | {at: $at, login: $mark.actor.login}
  ) catch {why: (if type == "string" then . else "the platform's record cannot be read" end)}
