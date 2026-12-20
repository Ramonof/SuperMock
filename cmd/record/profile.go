package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"gopkg.in/yaml.v3"
)

func profileFlags(flags *flag.FlagSet, profile *string) {
	set := func(value string) error {
		if *profile != "" || !models.ValidProfileName(value) {
			return errors.New("expected one profile name using letters, digits, hyphens or underscores")
		}
		*profile = value
		return nil
	}
	flags.Func("profile", "overlay a named profile from a sibling YAML file", set)
	flags.Func("p", "alias for --profile", set)
}

type recorderManifest struct {
	profileRaw  []byte
	DataSources map[string]localSourceSpec `yaml:"data_sources,omitempty"`
	Global      struct {
		RewriteOriginHostname bool `yaml:"rewriteOriginHostname"`
		HTTPS                 struct {
			Certificate *listenerCertificate `yaml:"certificate"`
		} `yaml:"https"`
	} `yaml:"global"`
	API      string                     `yaml:"api"`
	Services map[string]recorderService `yaml:"services"`
}

type recordingHTTPS struct {
	Port        int                  `yaml:"port"`
	Certificate *listenerCertificate `yaml:"certificate"`
}

type listenerCertificate struct {
	PEM      string  `yaml:"pem"`
	KeyStore string  `yaml:"keystore"`
	Password *string `yaml:"password"`
	Alias    string  `yaml:"alias"`
}

type serviceOpenAPI struct {
	ValidationMode *string `yaml:"validation_mode,omitempty"`
}

type recorderService struct {
	OpenAPI               *serviceOpenAPI   `yaml:"open_api,omitempty"`
	Slug                  string            `yaml:"slug,omitempty"`
	Description           string            `yaml:"description,omitempty"`
	Tags                  []string          `yaml:"tags,omitempty"`
	HTTPS                 *recordingHTTPS   `yaml:"https"`
	Name                  string            `yaml:"name"`
	Type                  string            `yaml:"type"`
	Target                string            `yaml:"target"`
	Originals             map[string]string `yaml:"originals"`
	Descriptor            string            `yaml:"descriptor"`
	Path                  string            `yaml:"path"`
	Port                  int               `yaml:"port"`
	Project               int               `yaml:"project"`
	CloudID               string            `yaml:"cloud_id"`
	Out                   string            `yaml:"out"`
	Cert                  string            `yaml:"cert"`
	Key                   string            `yaml:"key"`
	CA                    string            `yaml:"ca"`
	RewriteOriginHostname *bool             `yaml:"rewriteOriginHostname"`
}

// Profiles cannot replace the admin endpoint, service identities or protocol.
// Pointers distinguish an explicit port 0 or false from an inherited value.
type recorderProfile struct {
	Services map[string]*serviceOverrides `yaml:"services"`
}

type profileHTTPS struct {
	Port        *int                 `yaml:"port"`
	Certificate *listenerCertificate `yaml:"certificate"`
}

type serviceOverrides struct {
	OpenAPI               *serviceOpenAPI   `yaml:"open_api"`
	HTTPS                 *profileHTTPS     `yaml:"https"`
	Target                *string           `yaml:"target"`
	Originals             map[string]string `yaml:"originals"`
	Port                  *int              `yaml:"port"`
	Project               *int              `yaml:"project"`
	CloudID               *string           `yaml:"cloud_id"`
	Out                   *string           `yaml:"out"`
	Cert                  *string           `yaml:"cert"`
	Key                   *string           `yaml:"key"`
	CA                    *string           `yaml:"ca"`
	RewriteOriginHostname *bool             `yaml:"rewriteOriginHostname"`
}

func decodeRecorderYAML(path string, data []byte, dst any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("%s: expected a single YAML document", path)
	}
	// yaml.v3 treats null pointers like absent fields. In an overlay that
	// could silently route recordings to the base project or upstream.
	if _, ok := dst.(*recorderProfile); ok {
		var doc yaml.Node
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return err
		}
		if err := rejectNullOverrides(&doc); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

func rejectNullOverrides(node *yaml.Node) error {
	if node.ShortTag() == "!!null" {
		return fmt.Errorf("line %d: omit inherited fields instead of setting null", node.Line)
	}
	for _, child := range node.Content {
		if err := rejectNullOverrides(child); err != nil {
			return err
		}
	}
	return nil
}

func profilePath(config, profile string) string {
	ext := filepath.Ext(config)
	return strings.TrimSuffix(config, ext) + "-" + profile + ext
}

func localProjectID(id string) (int, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return 0, errors.New("cloud_id must be a positive local SuperMock project number")
	}
	return n, nil
}

func loadRecorderManifest(config, profile string) (recorderManifest, error) {
	raw, err := os.ReadFile(config)
	if err != nil {
		return recorderManifest{}, err
	}
	return parseRecorderManifest(config, profile, raw)
}

func parseRecorderManifest(config, profile string, raw []byte) (recorderManifest, error) {
	var m recorderManifest
	m.Global.RewriteOriginHostname = true
	if err := decodeRecorderYAML(config, raw, &m); err != nil {
		return m, err
	}
	if len(m.Services) == 0 {
		return m, errors.New("expected named recording services")
	}
	var overlay recorderProfile
	if profile != "" {
		if !models.ValidProfileName(profile) {
			return m, errors.New("invalid profile name")
		}
		path := profilePath(config, profile)
		data, err := os.ReadFile(path)
		if err != nil {
			return m, err
		}
		m.profileRaw = data
		if err := decodeRecorderYAML(path, data, &overlay); err != nil {
			return m, err
		}
		if len(overlay.Services) != len(m.Services) {
			return m, errors.New("profile must contain exactly the base services")
		}
	}
	for name, s := range m.Services {
		if s.CloudID != "" {
			if s.Project != 0 {
				return m, fmt.Errorf("service %s: choose project or cloud_id", name)
			}
			id, err := localProjectID(s.CloudID)
			if err != nil {
				return m, fmt.Errorf("service %s: %w", name, err)
			}
			s.Project = id
		}
		if _, ok := s.Originals["default"]; ok && s.Target != "" {
			return m, fmt.Errorf("service %s: choose target or originals.default", name)
		}
		if s.Originals == nil {
			s.Originals = make(map[string]string)
		}
		if s.Target != "" {
			s.Originals["default"] = s.Target
		}
		if profile != "" {
			p := overlay.Services[name]
			if p == nil {
				return m, fmt.Errorf("profile must define service %q (use {} to inherit)", name)
			}
			if err := p.apply(&s); err != nil {
				return m, fmt.Errorf("service %s: %w", name, err)
			}
		}
		if s.OpenAPI != nil && s.OpenAPI.ValidationMode != nil {
			switch *s.OpenAPI.ValidationMode {
			case "none":
			case "soft", "hard", "hard-spec":
				if strings.EqualFold(s.Type, "grpc") {
					return m, fmt.Errorf("service %s: open_api validation requires HTTP", name)
				}
			default:
				return m, fmt.Errorf("service %s: expected open_api.validation_mode none, soft, hard or hard-spec", name)
			}
		}
		if s.HTTPS != nil {
			s.HTTPS.Certificate = inheritListenerCertificate(s.HTTPS.Certificate, m.Global.HTTPS.Certificate)
		}
		s.Target = s.Originals["default"]
		m.Services[name] = s
	}
	return m, nil
}

func (p serviceOverrides) apply(s *recorderService) error {
	if _, ok := p.Originals["default"]; ok && p.Target != nil {
		return errors.New("choose target or originals.default in profile")
	}
	maps.Copy(s.Originals, p.Originals)
	if p.OpenAPI != nil && p.OpenAPI.ValidationMode != nil {
		s.OpenAPI = p.OpenAPI
	}
	if p.Target != nil {
		s.Originals["default"] = *p.Target
	}
	if p.HTTPS != nil {
		var merged recordingHTTPS
		if s.HTTPS != nil {
			merged = *s.HTTPS
		}
		if p.HTTPS.Port != nil {
			merged.Port = *p.HTTPS.Port
		}
		merged.Certificate = inheritListenerCertificate(p.HTTPS.Certificate, merged.Certificate)
		s.HTTPS = &merged
	}
	if p.Port != nil {
		s.Port = *p.Port
	}
	if p.RewriteOriginHostname != nil {
		s.RewriteOriginHostname = p.RewriteOriginHostname
	}
	if p.Cert != nil {
		s.Cert = *p.Cert
	}
	if p.Key != nil {
		s.Key = *p.Key
	}
	if p.CA != nil {
		s.CA = *p.CA
	}
	project := p.Project
	if p.CloudID != nil {
		if project != nil {
			return errors.New("choose project or cloud_id in profile")
		}
		id, err := localProjectID(*p.CloudID)
		if err != nil {
			return err
		}
		project = &id
	}
	if project != nil && p.Out != nil {
		return errors.New("choose project or out in profile")
	}
	if project != nil {
		s.Project, s.Out = *project, ""
	}
	if p.Out != nil {
		s.Out, s.Project = *p.Out, 0
	}
	return nil
}
