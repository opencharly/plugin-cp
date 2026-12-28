# plugin-cp

`charly cp <deployment> <from> <to>` for OpenCharly (`subcommand:cp`).

The command copies a file or a directory between your machine and a deployment. The path that starts with a
colon is in the deployment.

## What it provides

| Key | Word | Rows |
|---|---|---|
| `subcommand` | `cp` | `run` |

## How to use it

```bash
charly cp web ./site :/srv/          # to the deployment web, as /srv/site
charly cp web :/var/log/app.log .    # from it, into this directory
```

The driver of the deployment has to serve `copy`. When it does not, charly names the driver and copies nothing.

## OpenCharly

- Documentation: https://opencharly.ai
- Development happens in the [opencharly/opencharly](https://github.com/opencharly/opencharly) umbrella: its README is the development setup, its `AGENTS.md` is the rulebook.
- Issues: file them in this repository, through the org issue form.
