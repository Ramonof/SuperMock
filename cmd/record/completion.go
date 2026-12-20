package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
)

func completionCommand(args []string, in io.Reader, out, diag io.Writer) error {
	if len(args) == 0 || args[0] != "init" {
		return errors.New("usage: completion init [--shell bash|zsh|fish]")
	}
	fs := flag.NewFlagSet("completion init", flag.ContinueOnError)
	fs.SetOutput(diag)
	shell := fs.String("shell", "", "write the bash, zsh or fish completion script to stdout")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("choose a shell with --shell bash|zsh|fish")
	}
	if *shell == "" {
		choice, err := promptCLIValue(in, diag, "Shell (bash, zsh, fish): ", false)
		if err != nil {
			return err
		}
		*shell = strings.TrimSpace(choice)
		switch *shell {
		case "bash", "zsh":
			fmt.Fprintf(diag, "Enable in this shell with: source <(supermock completion init --shell %s)\n", *shell)
		case "fish":
			fmt.Fprintln(diag, "Enable in this shell with: supermock completion init --shell fish | source")
		default:
			return errors.New("choose bash, zsh or fish")
		}
	}
	script, err := completionScript(*shell)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, script)
	return err
}

// Read only option names from our own parsers' help. This keeps the script in
// sync with the CLI without invoking it or accessing the API on every Tab.
var helpOption = regexp.MustCompile("(?m)^  -([A-Za-z0-9][A-Za-z0-9-]*)(?:[ \t]|$)")

func completionOptions(path string) (string, error) {
	var help strings.Builder
	args := append(strings.Fields(path), "--help")
	err := runCommand(args, &help, &help)
	if !errors.Is(err, flag.ErrHelp) {
		return "", fmt.Errorf("cannot read options for %s", path)
	}
	var words []string
	if strings.HasPrefix(path, "config ") && path != "config clear" {
		words = append(words, "api_endpoint", "api_token")
	}
	for _, match := range helpOption.FindAllStringSubmatch(help.String(), -1) {
		prefix := "--"
		if len(match[1]) == 1 {
			prefix = "-"
		}
		words = append(words, prefix+match[1])
	}
	return strings.Join(words, " "), nil
}

func completionScript(shell string) (string, error) {
	var script strings.Builder
	switch shell {
	case "bash":
		script.WriteString(`_supermock() {
  local first="" second="" choices=""
  if (( COMP_CWORD > 1 )); then first="${COMP_WORDS[1]}"; fi
  if (( COMP_CWORD > 2 )); then second="${COMP_WORDS[2]}"; fi
  case "$first:$second" in
`)
	case "zsh":
		script.WriteString(`_supermock() {
  local first="" second=""
  local -a choices
  if (( CURRENT > 2 )); then first="$words[2]"; fi
  if (( CURRENT > 3 )); then second="$words[3]"; fi
  case "$first:$second" in
`)
	case "fish":
		script.WriteString(`function __supermock_choices
  set -l words (commandline -opc)
  set -l first ''
  set -l second ''
  if test (count $words) -gt 1; set first $words[2]; end
  if test (count $words) -gt 2; set second $words[3]; end
  switch "$first:$second"
`)
	default:
		return "", errors.New("choose bash, zsh or fish")
	}
	emit := func(key, values string) {
		values = strings.TrimSpace(values + " -h --help -V --version")
		switch shell {
		case "bash":
			fmt.Fprintf(&script, "    %s) choices='%s' ;;\n", key, values)
		case "zsh":
			fmt.Fprintf(&script, "    %s) choices=(%s) ;;\n", key, values)
		case "fish":
			fmt.Fprintf(&script, "    case '%s'\n      printf '%%s\\n' %s\n", key, values)
		}
	}
	var names []string
	for _, cmd := range cliCommands {
		names = append(names, cmd.name)
	}
	emit(":", strings.Join(names, " "))
	for _, cmd := range cliCommands {
		if cmd.actions == "" {
			options, err := completionOptions(cmd.name)
			if err != nil {
				return "", err
			}
			emit(cmd.name+":*", options)
			continue
		}
		emit(cmd.name+":", cmd.actions)
		for _, action := range strings.Fields(cmd.actions) {
			options, err := completionOptions(cmd.name + " " + action)
			if err != nil {
				return "", err
			}
			emit(cmd.name+":"+action, options)
		}
	}
	switch shell {
	case "bash":
		script.WriteString(`  esac
  COMPREPLY=( $(compgen -W "$choices" -- "${COMP_WORDS[COMP_CWORD]}") )
}
complete -o default -F _supermock supermock supermock.exe
`)
	case "zsh":
		script.WriteString(`  esac
  compadd -- "${choices[@]}" || _files
}
compdef _supermock supermock supermock.exe
`)
	case "fish":
		script.WriteString(`  end
end
complete -c supermock -a '(__supermock_choices)'
complete -c supermock.exe -a '(__supermock_choices)'
`)
	}
	return script.String(), nil
}
