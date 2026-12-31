# DESIGN.md — plugin-cp: the word `cp`

The umbrella `DESIGN.md` holds the laws and the rules general to every word. This file holds the design of
the word `cp`, which this repository serves. Its rules have ids of their own, `D-CP-<n>`.

**D-CP-1 The `cp` command copies a file or a directory between this machine and a deployment:**
`charly cp <deployment> <from> <to>`. The path that starts with a colon is in the deployment; exactly one of
the two paths starts with a colon. In the deployment a path that ends with a slash is the directory to copy
into, and any other path is the new name.

**D-CP-2 `cp` is the person's own hand on the node they named (D-CMD-4's exception, D-CHARLY-2):** its
entry asks core for a step with `attach` in that node, which carries the file or directory the person sends
there, or brings one out to the person — the rule's own example of copying a file of that person into a node,
and a file that stays the person's own. Nothing else changes: no action of the node's plan runs and its state
stays as it was. The files go over one tar archive with one top entry. A path in the deployment that ends
with a slash must name a directory that is there, or the answer is `not_found`. A node whose word does not
serve copying, or reaches the files only while it runs or only through a program it does not have, answers
`unavailable` and names what is missing.
