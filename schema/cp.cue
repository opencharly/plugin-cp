package schema

import "github.com/opencharly/spec/schema"

// The arguments of `charly cp` (D-CP-1).
#CpArg: {
	// The deployment that files are copied to or from (D-CP-1).
	deployment!: schema.#Ref
	// What is copied: a file or a directory. A path that starts with a colon is in the deployment (D-CP-1).
	from!: schema.#Text
	// Where it goes (D-CP-1). Exactly one of the two paths starts with a colon. In the deployment, a path that ends with a slash is the directory to copy into, and any other path is the new name.
	to!: schema.#Text
}

// The command `cp`: copy a file or a directory between here and a deployment, as a person does by hand (D-CP-1, D-CP-2).
#CpSubcommand: schema.#CommandRow & {
	deadline: "24h"
	mutates:  false
	argument: #CpArg
	place: ["deployment", "from", "to"]
}
