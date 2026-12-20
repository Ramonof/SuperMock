package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/term"
)

const defaultAPI = "http://127.0.0.1:8080"

type cliConfig struct {
	Endpoint string `json:"api_endpoint,omitempty"`
	Token    string `json:"api_token,omitempty"`
	// A manifest or an endpoint override must never redirect a saved credential.
	TokenEndpoint string `json:"token_endpoint,omitempty"`
}

func cliConfigPath() (string, error) {
	dir := strings.TrimSpace(os.Getenv("WMC_CONFIG_DIR"))
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "supermock")
	}
	return filepath.Join(dir, "supermock-cli.json"), nil
}

func normalizeAPI(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#\\") || strings.HasSuffix(u.Host, ":") {
		return "", errors.New("invalid SuperMock server URL")
	}
	if u.Port() != "" {
		n, err := strconv.Atoi(u.Port())
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid SuperMock server port")
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func validAPIToken(value string) bool {
	if len(value) == 0 || len(value) > 32<<10 {
		return false
	}
	for _, c := range value {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}

func readCLIConfig() (cliConfig, error) {
	path, err := cliConfigPath()
	if err != nil {
		return cliConfig{}, err
	}
	data, err := readSyncFile(path, 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		return cliConfig{}, nil
	}
	if err != nil {
		return cliConfig{}, err
	}
	var cfg cliConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	invalid := errors.New("invalid SuperMock CLI configuration; use config clear to reset")
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return cliConfig{}, invalid
	}
	for _, endpoint := range []string{cfg.Endpoint, cfg.TokenEndpoint} {
		if endpoint != "" {
			if normalized, err := normalizeAPI(endpoint); err != nil || normalized != endpoint {
				return cliConfig{}, invalid
			}
		}
	}
	if (cfg.Token == "") != (cfg.TokenEndpoint == "") || cfg.Token != "" && !validAPIToken(cfg.Token) {
		return cliConfig{}, invalid
	}
	return cfg, nil
}

func (cfg cliConfig) save() error {
	path, err := cliConfigPath()
	if err != nil {
		return err
	}
	if cfg == (cliConfig{}) {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(cfg)
	if err != nil || len(data) > 64<<10 {
		return errors.New("CLI configuration is too large")
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".supermock-cli-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	return publishTemp(f, path, data, true)
}

func (cfg cliConfig) endpoint(api string) (string, error) {
	if api == "" {
		api = strings.TrimSpace(os.Getenv("WMC_API_ENDPOINT"))
	}
	if api == "" {
		api = cfg.Endpoint
	}
	if api == "" {
		api = defaultAPI
	}
	return normalizeAPI(api)
}

func environmentToken() (string, string) {
	for _, key := range []string{"SUPERMOCK_TOKEN", "WMC_API_TOKEN"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value, key
		}
	}
	return "", ""
}

func (cfg cliConfig) credentials(api string) (string, string, error) {
	endpoint, err := cfg.endpoint(api)
	if err != nil {
		return "", "", err
	}
	if token, source := environmentToken(); source != "" {
		if !validAPIToken(token) {
			return "", "", fmt.Errorf("invalid %s", source)
		}
		return endpoint, token, nil
	}
	if cfg.Token == "" {
		return "", "", errors.New("set SUPERMOCK_TOKEN, WMC_API_TOKEN or config set api_token for the SuperMock API")
	}
	if endpoint != cfg.TokenEndpoint {
		return "", "", errors.New("saved token belongs to a different SuperMock endpoint")
	}
	return endpoint, cfg.Token, nil
}

func (cfg *cliConfig) setToken(endpoint, token string) error {
	if !validAPIToken(token) {
		return errors.New("invalid SuperMock API token")
	}
	cfg.Token, cfg.TokenEndpoint = token, endpoint
	return cfg.save()
}

func promptCLIValue(in io.Reader, errOut io.Writer, prompt string, secret bool) (string, error) {
	if _, err := fmt.Fprint(errOut, prompt); err != nil {
		return "", err
	}
	if file, ok := in.(*os.File); secret && ok && term.IsTerminal(int(file.Fd())) {
		line, err := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(errOut)
		if err != nil {
			return "", errors.New("cannot read secret from terminal")
		}
		return string(line), nil
	}
	line, err := bufio.NewReader(io.LimitReader(in, 65537)).ReadString('\n')
	if err != nil && err != io.EOF || len(line) > 65536 {
		return "", errors.New("cannot read CLI input")
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
}

func configCommand(args []string, in io.Reader, out, errOut io.Writer) error {
	const usage = "usage: config get|unset api_token|api_endpoint, config set api_token|api_endpoint [VALUE], or config clear"
	if len(args) > 0 && len(args) <= 2 && (args[len(args)-1] == "--help" || args[len(args)-1] == "-h") {
		fmt.Fprintln(out, usage)
		return flag.ErrHelp
	}
	if len(args) == 1 && args[0] == "clear" {
		return (cliConfig{}).save()
	}
	if len(args) < 2 || len(args) > 3 || len(args) == 3 && args[0] != "set" || (args[1] != "api_endpoint" && args[1] != "api_token") {
		return errors.New(usage)
	}
	cfg, err := readCLIConfig()
	if err != nil {
		return err
	}
	secret := args[1] == "api_token"
	switch args[0] {
	case "get":
		value := cfg.Endpoint
		if secret {
			value = cfg.Token
		}
		if value != "" {
			_, err = fmt.Fprintln(out, value)
		}
		return err
	case "unset":
		if secret {
			cfg.Token, cfg.TokenEndpoint = "", ""
		} else {
			cfg.Endpoint = ""
		}
		return cfg.save()
	case "set":
		var value string
		if len(args) == 3 {
			value = args[2]
		} else {
			value, err = promptCLIValue(in, errOut, args[1]+": ", secret)
			if err != nil {
				return err
			}
		}
		if secret {
			endpoint, err := cfg.endpoint("")
			if err != nil {
				return err
			}
			if err := cfg.setToken(endpoint, value); err != nil {
				return err
			}
			if _, source := environmentToken(); source != "" {
				fmt.Fprintf(errOut, "%s overrides the saved API token\n", source)
			}
			return nil
		}
		cfg.Endpoint, err = normalizeAPI(value)
		if err != nil {
			return err
		}
		return cfg.save()
	}
	return errors.New(usage)
}
