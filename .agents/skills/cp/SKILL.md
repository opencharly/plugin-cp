---
name: cp
description: |-
  Copy a file or a directory to or from a deployment with `charly cp <deployment> <from> <to>`.
---

# Copy files to and from a deployment

`charly cp <deployment> <from> <to>` copies one file or one directory. The path that starts with a colon is in the
deployment, and it is absolute. The other one is on this machine.

```bash
charly cp web ./site.conf :/etc/app/site.conf   # to the deployment, under a new name
charly cp web ./site :/srv/                     # into the directory /srv, as /srv/site
charly cp web :/var/log/app.log .               # from the deployment, into this directory
```

| Where it goes | What happens |
|---|---|
| in the deployment, the path ends with a slash | the copy goes into that directory, under its own name |
| in the deployment, any other path | that path is the name of the copy |
| on this machine, a directory that is there | the copy goes into it, under its own name |
| on this machine, any other path | that path is the name of the copy |

- The directory a copy goes into has to be there. Nothing creates it.
- On this machine, a file that already has the name of the copy is replaced once the whole copy has arrived. A directory that already has it is an error, and nothing is merged.
- In the deployment, its driver decides what happens to a file or directory that already has the name of the copy.
- Permissions are kept, and so are symbolic links inside a directory. Owners are not.
- When `<from>` is itself a link on this machine, what it leads to is copied, under the name of the link.
- On this machine, the time of each file is when it arrived.
- A socket, a pipe or a device is an error.
- It never starts or stops a deployment. Whether a stopped one can be copied to or from depends on its driver, and charly says so when it cannot.
- Two paths with a colon, or none, are an error.

| Result | When |
|---|---|
| exit 0 | the whole copy is in its place |
| exit 1 | the reason is on stderr. On this machine nothing has changed. The deployment may have a part of a copy that broke off |

An error that names a driver which "serves no such method" means that this driver cannot copy files. The command has no other way.
