package cp

import (
	"testing"

	"github.com/opencharly/sdk/plugintest"
)

func TestTheRepositorySaysWhatThePluginDescribes(t *testing.T) {
	plugintest.Repository(t, plugintest.Start(t, "./cmd/serve", nil))
}

// TestTheSchema: core takes the definition as a command's row (D-CLI-8), and the command names a deployment and two paths.
func TestTheSchema(t *testing.T) {
	plugintest.Schema(t, map[string]map[string]bool{
		"#CpArg": {
			`{"deployment": "web", "from": "a", "to": ":/srv/"}`:       true,
			`{"deployment": "app.web", "from": ":/srv/a", "to": "."}`:  true,
			`{"deployment": "web", "from": "a"}`:                       false,
			`{"deployment": "no name", "from": "a", "to": ":/srv/"}`:   false,
			`{"deployment": "web", "from": "", "to": ":/srv/"}`:        false,
			`{"deployment": "web", "from": "a", "to": ":/", "x": "y"}`: false,
		},
	})
}
