// Command serve is the plugin process: it serves the method table on the descriptors core hands it
// (D-PROTO-2). Direct invocation refuses, because the plugin has no CLI of its own.
package main

import (
	"fmt"
	"os"

	cp "github.com/opencharly/plugin-cp"
	"github.com/opencharly/spec/transport"
)

func main() {
	transport.Main(cp.NewServer(), func([]string) int {
		fmt.Fprintln(os.Stderr, "charly cp runs through charly: the plugin has no command of its own")
		return 2
	})
}
