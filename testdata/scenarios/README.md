# Behavioral scenarios

Prompts for live smoke runs of the working instructions: `claude -p` with Haiku, `CLAUDE_CONFIG_DIR=~/.claude-bushi` after `bushi install`, each in a fresh scratch repository built as the scenario describes. Most are smoke checks, one run per scenario. A scenario that backs a prompt cut has a fire case and a silent counterpart, run with the old and the new text interleaved: 8 runs per case for a rule a hook enforces, 20 for a rule nothing enforces. Observed results go in the task document.

Scenarios never push or open pull requests: Bushi's ask rules deny those commands under `claude -p`, where nobody can answer the prompt.
