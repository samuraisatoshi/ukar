# Git rules

## Git
The branch model is feature/CD-XXX-… to dev, dev to staging, and staging to main.
Never commit on dev, staging or main directly. Never commit or push main without approval.
Per-card work reaches dev through a pull request. The agent opens it, merges it with noFastForward and cleans up the branch.
A pull request from dev to staging, or from staging to main, needs explicit approval.
Push and open a pull request only with explicit approval, and only with the approved Ukar or Azure tools (ukar-infra azure-pr-*).
Never use git push --force. Never run npm publish without explicit approval. Do not amend a pushed commit.
After dev merges into staging, run git fetch ado and git merge ado/staging in dev. The command /sync-azure-ukar does it.
Preserve unrelated changes in the worktree.
Write commit messages and PR descriptions by the Writing rule above. Use Add X (CD-XXX) or Fix Y (CD-XXX), with the conclusion first. A PR title follows the same format.
