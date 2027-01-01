# Plan

Visitors open a website, or run `ssh <domain>`, and land in vzn. They explore the portfolio
with shell commands, and can ask an assistant, TARS, to guide them or do things for them.

Most visitors will use the website. SSH is a second way into the same shell.

## Steps

- [x] **1. Shell engine.** Parser, file tree, commands, pipes and redirection, run locally.
- [x] **project-view.** A separate project, built in as the first app. Later tools follow its
  pattern.
- [ ] **2. Website.** A Go server running one session per WebSocket, xterm.js in the browser, a
  short login sequence, black and grey industrial look, tab completion, command history and Ctrl-C. Limits on
  sessions per address and in total.
- [ ] **3. Portfolio commands.** `man`, `sysinfo`, `.vznrc`, a pager for `less`, and a vim-style
  form for leaving a message.
- [ ] **4. TARS.** Answers questions from the files in `content/`, and acts by typing vzn
  commands into the visitor's session. Uses the Gemini API's free tier. Humour and sarcasm settings. Rate limits and a daily
  spending limit.
- [ ] **5. SSH.** The same sessions over a real SSH server.

Everything must be free to run.

## Still open

- Domain and host. SSH needs a host that accepts raw TCP connections.
- Publishing project-view, then replacing the `replace` line in `go.mod` with a real version.
- How the site gets project-view's `config.json`. The `-projects` flag already accepts a path.
- Keeping `content/` current. The pages were generated once from portfolio-v1's data, dated
  2026-08-27.
