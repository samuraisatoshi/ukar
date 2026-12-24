#!/usr/bin/env bash
# CD-GUARDRAIL-NATIVE-SEARCH-BLOCK — regression test for the phase-2 native-search
# block policies (search.block-*) in scripts/lib/ukar-policy.js, plus the phase-1
# warn-only trim in guardrails.js. Run from anywhere: bash scripts/hooks/search-block.test.sh
# (the outer `bash <file>` command carries no codebase token, so it isn't self-blocked).
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"
export UKAR_ADDR="${UKAR_ADDR:-127.0.0.1:6583}"
fail=0
run(){ # name, payload, want_exit
  printf '%s' "$2" | node scripts/hooks/guardrails.js >/dev/null 2>&1
  local ec=$?
  if [ "$ec" != "$3" ]; then echo "FAIL [$1] exit=$ec want=$3"; fail=1; else echo "ok   [$1] exit=$ec"; fi
}
node --check scripts/lib/ukar-policy.js || fail=1
node --check scripts/hooks/guardrails.js || fail=1
# BLOCK (exit 2): native search over codebase
run "grep-tool"        '{"tool_name":"Grep","tool_input":{"pattern":"foo"}}' 2
run "glob-tool"        '{"tool_name":"Glob","tool_input":{"pattern":"**/*.go"}}' 2
run "bash-grep-dir"    '{"tool_name":"Bash","tool_input":{"command":"grep -rn foo internal/"}}' 2
run "bash-sed-file"    '{"tool_name":"Bash","tool_input":{"command":"sed -i \"\" s/a/b/ scripts/x.js"}}' 2
run "bash-cat-grep-go" '{"tool_name":"Bash","tool_input":{"command":"cat x.go | grep func"}}' 2
# ALLOW (exit 0): ops/pipelines with no codebase token, and find/awk/Read (warn-only)
run "ps-grep"          '{"tool_name":"Bash","tool_input":{"command":"ps aux | grep ukar-core"}}' 0
run "gitlog-grep"      '{"tool_name":"Bash","tool_input":{"command":"git log --oneline | grep CD"}}' 0
run "npmtest-grep"     '{"tool_name":"Bash","tool_input":{"command":"npm test 2>&1 | grep -i fail"}}' 0
run "find-warn"        '{"tool_name":"Bash","tool_input":{"command":"find internal/ -name foo.log"}}' 0
run "git-status"       '{"tool_name":"Bash","tool_input":{"command":"git status"}}' 0
# phase 3 (CD-GUARDRAIL-NATIVE-RW-BLOCK): native Read/Edit/Write of repo files blocked; outside-repo allowed
run "read-repo-go"     '{"tool_name":"Read","tool_input":{"file_path":"'"$ROOT"'/internal/app/runbook/service.go"}}' 2
run "edit-repo-go"     '{"tool_name":"Edit","tool_input":{"file_path":"'"$ROOT"'/internal/x.go","old_string":"a","new_string":"b"}}' 2
run "write-repo-go"    '{"tool_name":"Write","tool_input":{"file_path":"'"$ROOT"'/internal/new.go","content":"x"}}' 2
run "read-tmp-go-ok"   '{"tool_name":"Read","tool_input":{"file_path":"/tmp/outside.go"}}' 0
run "write-tmp-ok"     '{"tool_name":"Write","tool_input":{"file_path":"/tmp/outside.txt","content":"x"}}' 0
# false-positive guards: grep/sed/find mentioned inside a string arg are NOT a search op
run "commit-msg-grep"  '{"tool_name":"Bash","tool_input":{"command":"git commit scripts/x.js -m \"fix grep/rg/sed over internal/ codebase\""}}' 0
run "gitlog--grep"     '{"tool_name":"Bash","tool_input":{"command":"git log --grep=CD internal/"}}' 0
run "compound-add-grep" '{"tool_name":"Bash","tool_input":{"command":"git add scripts/x.js && git status | grep foo"}}' 0
[ "$fail" = 0 ] && echo "ALL PASS" || { echo "FAILURES"; exit 1; }
