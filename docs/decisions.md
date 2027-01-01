# Decisions

**One engine for every way in.** The website, SSH and TARS all call `Session.Exec`. Anything
fixed or limited there applies to all of them.

**Commands are Go functions, not programs.** Running real programs would need a container per
visitor, and every mistake in its setup would be a way out. The cost is that each command has
to be written here, and supports only the common options.

**Strict about syntax it doesn't support.** `$(...)`, `&`, `( )` and `<<` give an error that
says so. Treating them as text would look like a bug in the shell.

**Variables aren't split into words.** As in zsh, `$A` is always one argument. Bash's splitting
mostly surprises people.

**`/tmp` is writable, in memory and private.** Redirection is pointless without somewhere to
write. It is limited to 256 KB and 128 entries, and is discarded with the session.

**Pipeline stages run concurrently.** With real pipes, `seq 1000000 | head` stops early, as
people expect. Running stages one at a time would have to hold all their output in memory.

**TARS gets a visitor's powers and no others.** It types commands that the visitor can see, so a
prompt that tricks it can do nothing the visitor couldn't already do.

**Tools are separate projects, imported as Go packages.** Each has its own repository and works
without vzn. vzn imports the part that shows things and supplies it as a `shell.App`. The
alternative, running the installed program, would mean starting processes for visitors.

**Visitors can't run a tool's settings commands.** `project-view configure` is refused on the
site, even with the password, so there is nothing to guess. The owner configures it on their own
computer and publishes `config.json`.

**The theme belongs to the website.** vzn itself uses only the terminal's own colours, so run
locally it matches the computer it's on.
