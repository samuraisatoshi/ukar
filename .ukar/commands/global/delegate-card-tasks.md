---
description: Delegate card-tasks in doing to named teammates through the Agent tool
---
# Delegate Card-Tasks


Delegate card-tasks to named teammates through the Agent tool.

## How

For each card-task in `doing`, declare one teammate. Give it a persona, skills, the card scope context, and the mission to deliver that one card-task.

Tell each teammate the Ukar governance rules:

1. Use Ukar tools before native tools (file, bash, grep) when an equivalent exists.
2. For shell commands, use `system_bash-async` instead of sync bash when the task does not block the flow.
3. Search the codebase with `domainmap_*` and `rag_*`. Use bash or grep only when they fail.
4. Register the teammate in the A2A roster so agents can send messages to each other.
5. Never commit, open a PR or deploy. Only the orchestrator does these actions.
6. Never guess the syntax of an Ukar tool. Ask `rag_oracle-search` before you try.

## Last line of every brief

Reply in English, ASD-STE100, short sentences.
