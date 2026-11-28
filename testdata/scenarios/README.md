# Behavioral scenarios

Prompts for live smoke runs of the working instructions: `claude -p` with Haiku, `CLAUDE_CONFIG_DIR=~/.claude-bushi` after `bushi install`, each in a fresh scratch repository built as the scenario describes. They are smoke checks, not calibration: one run per scenario, the observed result recorded in the task document.

Scenarios never push or open pull requests: Bushi's ask rules deny those commands under `claude -p`, where nobody can answer the prompt.
