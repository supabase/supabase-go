module github.com/supabase/supabase-go/tools/go/gopls

// The go line in this directory's go.work must be at least this version.
go 1.27.0

// gopls has this module of its own rather than a tool line in tools/go because
// it imports golang.org/x/tools internal packages, which carry no compatibility
// promise, so each gopls release requires the exact golang.org/x/tools commit
// it was built against. In a shared module, minimum version selection merges
// every tool's requirements, and a sibling bump (revive requiring a newer
// tagged golang.org/x/tools, say) would float gopls past that commit and break
// its build. Here its requirement is the only golang.org/x/tools constraint,
// as the Go team ships gopls: installed standalone, its own go.mod governing.
tool golang.org/x/tools/gopls

require (
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/fatih/camelcase v1.0.0 // indirect
	github.com/fatih/gomodifytags v1.17.1-0.20250423142747-f3939df9aa3c // indirect
	github.com/fatih/structtag v1.2.0 // indirect
	github.com/fsnotify/fsnotify v1.9.0 // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/modelcontextprotocol/go-sdk v1.8.0 // indirect
	github.com/segmentio/asm v1.2.1 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/exp/typeparams v0.0.0-20261113113407-e3970619a1a4 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/oauth2 v0.38.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/telemetry v0.0.0-20261116191925-e77a43154acb // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	golang.org/x/tools v0.53.1-0.20261204192905-8cc1ff0a71e0 // indirect
	golang.org/x/tools/gopls v0.25.0 // indirect
	golang.org/x/vuln v1.9.0 // indirect
	honnef.co/go/tools v0.8.2 // indirect
	mvdan.cc/gofumpt v0.12.0 // indirect
	mvdan.cc/xurls/v2 v2.6.0 // indirect
)
