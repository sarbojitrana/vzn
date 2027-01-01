# Decisions

**vzn is a general shell and has no policy.** It doesn't know about portfolios, visitors or
read-only modes. Whoever runs it decides what it may do, with the operating system's own
controls. An earlier version had a built-in sandbox; it is in the history at `0b3bb7f`.

**System programs come first, and vzn's own tools are the fallback.** People expect the full
`ls` they already have. On a system with nothing but vzn, its own versions take over.

**Included tools run as separate processes.** The shell starts itself again under the tool's
name, as BusyBox does. Ctrl-C, pipes and crashes then work as for any program, with no special
cases in the shell.

**Pipes are real pipes, and streams are real files.** Programs get them directly. `yes | head`
stops because the kernel tells `yes` that nobody is reading.

**No job control.** Ctrl-Z is ignored, in vzn and in what it runs. Without `fg`, a suspended
program would be stuck for good.

**Variables aren't split into words.** As in zsh, `$A` is always one argument. Bash's splitting
mostly surprises people.

**Strict about syntax it doesn't support.** `$(...)`, `&`, `( )` and `<<` give an error that
says so, rather than being treated as text.

**`.` in PATH is ignored.** Otherwise a downloaded folder containing a file called `ls` could
run it.

**Only the terminal's basic colours.** Each terminal theme defines those itself, so vzn matches
the computer it's on.

**The terminal is told what the shell is doing.** vzn announces the folder (OSC 7) and where each
prompt and each command's output starts and ends (OSC 133). Both are common conventions.
Terminals that don't know them ignore them.

**The line editor is vzn's own.** It reads one byte at a time, so that anything typed early stays
in the terminal for the program that the line starts. It only needs a terminal that can move the
cursor up and right; with `TERM=dumb` vzn uses plain input.
