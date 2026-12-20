package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"SuperStub/internal/domain/models"
)

func templatesCommand(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "create" {
		return createTemplateProject(ctx, args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "list" {
		return listTemplates(ctx, args[1:], stdout, stderr)
	}
	if len(args) == 0 || args[0] != "sync" {
		return errors.New("use templates list|create|sync")
	}
	flags := flag.NewFlagSet("templates sync", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var dirs []string
	flags.Func("wiremock-dir", "directory containing wiremock.yaml (repeatable)", func(path string) error {
		if strings.TrimSpace(path) == "" {
			return errors.New("expected a directory")
		}
		dirs = append(dirs, path)
		return nil
	})
	api := flags.String("api", "", "SuperMock server URL")
	preview := flags.Bool("dry-run", false, "preview without publishing")
	prune := flags.Bool("prune", true, "remove remote-only templates after confirmation")
	noPrune := flags.Bool("no-prune", false, "keep remote-only templates")
	var force bool
	flags.BoolVar(&force, "force", false, "skip prune confirmation")
	flags.BoolVar(&force, "f", false, "alias for --force")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if err := nestedDefaults(flags, "templates", "sync", "wiremock-dir", "dry-run"); err != nil {
		return err
	}
	var hasPrune bool
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "prune" {
			hasPrune = true
		}
	})
	if flags.NArg() != 0 || hasPrune && *noPrune {
		return errors.New("choose --prune or --no-prune and no positional arguments")
	}
	if *noPrune {
		*prune = false
	}
	if force && !*prune {
		return errors.New("--force requires --prune")
	}
	if len(dirs) == 0 {
		dirs = []string{".wiremock"}
	}
	admin, err := newAdminClient(*api)
	if err != nil {
		return err
	}
	items, err := readTemplates(dirs)
	if err != nil {
		return err
	}
	input := models.TemplateSync{Templates: items, Prune: *prune, DryRun: true}
	plan, err := admin.syncTemplatePlan(ctx, input)
	if err != nil {
		return err
	}
	if err = verifyTemplatePlan(input, plan); err != nil {
		return err
	}
	var deletes []string
	changes := 0
	for _, action := range plan.Actions {
		if _, err := fmt.Fprintf(stdout, "%s %q (%s)\n", action.Action, sourceLabel(action.Name), sourceLabel(action.Slug)); err != nil {
			return err
		}
		switch action.Action {
		case "create", "update":
			changes++
		case "delete":
			deletes = append(deletes, sourceLabel(action.Slug))
		}
	}
	if *preview || changes+len(deletes) == 0 {
		_, err = fmt.Fprintf(stdout, "Preview: %d to sync, %d to delete\n", changes, len(deletes))
		return err
	}
	if len(deletes) > 0 && !force {
		if _, err = fmt.Fprintf(stderr, "Delete %d remote template(s) at %s (%s)? [y/N] ", len(deletes), admin.base, strings.Join(deletes, ", ")); err != nil {
			return err
		}
		scanner := bufio.NewScanner(stdin)
		if !scanner.Scan() {
			return errors.New("template sync cancelled")
		}
		answer := strings.ToLower(strings.TrimSpace(scanner.Text()))
		if answer != "yes" && answer != "y" {
			return errors.New("template sync cancelled")
		}
	}
	input.Revision = plan.Revision
	input.DryRun = false
	result, err := admin.syncTemplatePlan(ctx, input)
	if err != nil {
		return err
	}
	if result.Revision != plan.Revision || !slices.Equal(plan.Actions, result.Actions) {
		return errors.New("unexpected publication response; check the catalogue before retrying")
	}
	_, err = fmt.Fprintf(stdout, "Synced %d template(s), deleted %d\n", changes, len(deletes))
	return err
}

func (c *adminClient) syncTemplatePlan(ctx context.Context, in models.TemplateSync) (models.TemplatePlan, error) {
	var result models.TemplatePlan
	body, err := json.Marshal(in)
	if err != nil {
		return result, err
	}
	if len(body) > models.TemplateSyncLimit {
		return result, errors.New("template sync exceeds 64 MiB")
	}
	err = c.requestWithType(ctx, http.MethodPost, "/api-templates/sync", body, "application/json", &result)
	return result, err
}

func verifyTemplatePlan(input models.TemplateSync, plan models.TemplatePlan) error {
	invalid := errors.New("invalid catalogue preview")
	if len(plan.Revision) != 64 || len(plan.Actions) > 1000 {
		return invalid
	}
	local := map[string]string{}
	for _, item := range input.Templates {
		local[item.Slug] = item.Name
	}
	seen := map[string]bool{}
	for _, action := range plan.Actions {
		if action.Slug == "" || seen[action.Slug] {
			return invalid
		}
		seen[action.Slug] = true
		name, exists := local[action.Slug]
		if exists {
			if name != action.Name || (action.Action != "create" && action.Action != "update" && action.Action != "unchanged") {
				return invalid
			}
			delete(local, action.Slug)
		} else if input.Prune && action.Action != "delete" || !input.Prune && action.Action != "keep" {
			return invalid
		}
	}
	if len(local) > 0 {
		return invalid
	}
	return nil
}
