# DESIGN.md — plugin-cp: the word `cp`

The umbrella `DESIGN.md` holds the laws and the rules general to every word. This file holds the design of
the word `cp`, which this repository serves. Its rules have ids of their own, `D-CP-<n>`.

**D-CP-1 The `cp` command copies a file or a directory between this machine and a deployment:**
`charly cp <deployment> <from> <to>`. The path that starts with a colon is in the deployment; exactly one of
the two paths starts with a colon. In the deployment a path that ends with a slash is the directory to copy
into, and any other path is the new name.

**D-CP-2 `cp` is what a person does by hand (D-CMD-4, D-CHARLY-2): they copy a file or a directory of
theirs into the deployment they named, or out of it to where they are, and nothing else changes.** D-CMD-4's
exception names copying a file of that person into a node: the driver of the deployment serves that copy
there, and core carries the other side, so no plan of the node runs and its state stays as it was. `into`
names a directory that is there, in which the archive is unpacked; `from` names a file or a directory, the
one top entry of the archive; what is not there is `not_found`. A driver that does not serve copying is named
and nothing is copied; a driver that reaches the files only while the node runs, or only through a program it
does not have, answers `unavailable` and names what is missing.
