# What mark.jq and check.sh both ask of the platform's record of a branch: a
# list of updates, newest first, each with what the branch was at before and
# after it. check.sh puts this text in front of the programs that use it.

# Times are compared as text, which holds only when all have this one form.
def is_time: type == "string" and test("^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z\\z");

def is_commit: type == "string" and test("^([0-9a-f]{40}|[0-9a-f]{64})\\z");

# unbroken tells whether each update starts where the one before it ended, and
# says when it was. A gap would be an update that nobody is named for. An empty
# record says nothing, so it is not unbroken.
def unbroken: . as $list
  | length > 0
    and all(.[]; (.timestamp | is_time) and (.before | is_commit) and (.after | is_commit))
    and all(range(1; length); $list[. - 1].before == $list[.].after);
