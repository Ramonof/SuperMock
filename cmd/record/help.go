package main

import (
	"fmt"
	"io"
	"runtime/debug"
	"strings"
)

type cliCommand struct {
	name, actions, description string
}

var cliCommands = []cliCommand{
	{"login", "", "Sign in through the browser or terminal"},
	{"whoami", "", "Show the authenticated account"},
	{"logout", "", "Remove saved credentials"},
	{"config", "get set unset clear", "Manage the API endpoint and token"},
	{"mock-apis", "list create delete pull push", "Manage projects and sync local mock APIs"},
	{"record", "", "Record or forward requests to one service"},
	{"record-many", "", "Record multiple services from a manifest"},
	{"import", "", "Import stubs, recordings or API definitions"},
	{"open-api", "pull push", "Sync an OpenAPI document"},
	{"graphql", "pull push", "Sync a GraphQL schema"},
	{"run", "", "Run local mock APIs"},
	{"serve", "", "Serve mock APIs with Runner"},
	{"environments", "create", "Create an environment"},
	{"templates", "list create sync", "Browse and sync templates or create a mock API from one"},
	{"data-sources", "list pull push", "List and sync CSV data sources"},
	{"completion", "init", "Generate a script for shell completion"},
	{"mcp", "", "Start the MCP server on standard input and output"},
}

// Match only the command prefix. Option values, filenames and credentials
// that look like global flags must stay with their own parser.
func cliPath(args []string) (cliCommand, int) {
	if len(args) > 0 {
		for _, cmd := range cliCommands {
			if args[0] != cmd.name {
				continue
			}
			if len(args) > 1 {
				for _, action := range strings.Fields(cmd.actions) {
					if args[1] == action {
						return cmd, 2
					}
				}
			}
			return cmd, 1
		}
	}
	return cliCommand{}, 0
}

func commandInfo(args []string, out io.Writer) (bool, error) {
	cmd, n := cliPath(args)
	if len(args) != n+1 {
		return false, nil
	}
	if args[n] == "--version" || args[n] == "-V" {
		_, err := fmt.Fprintln(out, "SuperMock CLI", cliVersion)
		return true, err
	}
	if args[n] != "--help" && args[n] != "-h" {
		return false, nil
	}
	if n == 0 {
		var b strings.Builder
		b.WriteString("SuperMock CLI\n\nUsage: supermock COMMAND [OPTIONS]\n\nCommands:\n")
		for _, entry := range cliCommands {
			fmt.Fprintf(&b, "  %-16s %s\n", entry.name, entry.description)
		}
		b.WriteString("\n  -h, --help       Show help\n  -V, --version    Show the CLI version\n\nUse supermock COMMAND --help for options or subcommands.\n")
		_, err := io.WriteString(out, b.String())
		return true, err
	}
	if n == 1 && cmd.actions != "" {
		_, err := fmt.Fprintf(out, "%s\n\nUsage: supermock %s <%s> [OPTIONS]\n\nUse supermock %s COMMAND --help for options.\n", cmd.description, cmd.name, strings.ReplaceAll(cmd.actions, " ", "|"), cmd.name)
		return true, err
	}
	return false, nil
}

var cliVersion = func() string {
	info, _ := debug.ReadBuildInfo()
	return buildVersion(info)
}()

func buildVersion(info *debug.BuildInfo) string {
	if info == nil {
		return "dev"
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	version, dirty := "dev", ""
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			if s.Value != "" {
				version += "+" + s.Value[:min(len(s.Value), 12)]
			}
		case "vcs.modified":
			if s.Value == "true" {
				dirty = ".dirty"
			}
		}
	}
	return version + dirty
}
