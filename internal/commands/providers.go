package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aniloom.local/aniloom/internal/provider"
	"aniloom.local/aniloom/internal/tui"
)

const providerUsage = `Usage: aniloom providers COMMAND

  list [--json]             List built-in and installed providers
  info ID                   Show capabilities or the installed manifest
  add DIRECTORY             Validate and install a local package
  remove ID                 Remove an installed package
  enable ID --approve       Approve the installed code and permissions
  disable ID                Revoke approval
  update ID                 Reserved for a future update mechanism
  doctor [--json]           Check local setup and installed package integrity
`

type check struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type providerRow struct {
	provider.Metadata
	Status string `json:"status"`
}

func (a App) providerStore() (provider.Store, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return provider.Store{}, err
	}
	reserved := make(map[string]bool)
	for _, p := range a.registry.Providers() {
		reserved[p.Metadata().ID] = true
	}
	return provider.Store{Dir: filepath.Join(config, "aniloom", "providers"), Reserved: reserved}, nil
}

func (a App) providers(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprint(a.out, providerUsage)
		return err
	}
	action, args := args[0], args[1:]
	if action == "doctor" {
		return a.doctor(ctx, args, false)
	}
	if action == "list" {
		return a.listProviders(ctx, args)
	}
	if (action == "enable" && len(args) != 2) || (action != "enable" && len(args) != 1) {
		return errors.New("check usage with aniloom providers --help")
	}
	id := args[0]
	if action == "info" {
		if p, ok := a.registry.Find(id); ok {
			return a.providerJSON(a.builtinRow(ctx, p))
		}
	}
	store, err := a.providerStore()
	if err != nil {
		return err
	}
	switch action {
	case "info":
		installed, err := store.Info(id)
		if err != nil {
			return err
		}
		return a.providerJSON(struct {
			provider.Installed
			Status string `json:"status"`
		}{installed, installedStatus(installed)})
	case "add":
		m, err := store.Add(id)
		if err == nil {
			fmt.Fprintf(a.out, "Installed %s %s. Review permissions with providers info %s.\n", m.ID, m.Version, m.ID)
		}
		return err
	case "remove":
		return store.Remove(id)
	case "enable":
		if args[1] != "--approve" {
			return fmt.Errorf("review providers info %s, then run providers enable %s --approve", id, id)
		}
		if err := store.Approve(id); err != nil {
			return err
		}
		_, err := fmt.Fprintln(a.out, "Approval recorded. JavaScript execution is unavailable in this release.")
		return err
	case "disable":
		return store.Disable(id)
	case "update":
		if _, err := store.Info(id); err != nil {
			return err
		}
		return errors.New("provider updates are unavailable; remove and add a reviewed local package")
	default:
		return fmt.Errorf("unknown providers command %q", action)
	}
}

func (a App) providerJSON(value any) error {
	encoder := json.NewEncoder(a.out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func (a App) builtinRow(ctx context.Context, p provider.Provider) providerRow {
	row := providerRow{Metadata: p.Metadata(), Status: "available; network unverified"}
	switch row.ID {
	case "crunchyroll":
		row.Status = "available for official URLs"
	}
	if checker, ok := p.(provider.HealthChecker); ok {
		ctx, cancel := context.WithTimeout(ctx, provider.RequestTimeout)
		defer cancel()
		row.Status = "ready"
		if err := checker.Health(ctx); err != nil {
			row.Status = "unavailable: " + err.Error()
		}
	}
	return row
}

func installedStatus(item provider.Installed) string {
	if item.Approved {
		return "approved; runtime unavailable"
	}
	return "disabled"
}

func (a App) listProviders(ctx context.Context, args []string) error {
	flags := a.flags("providers list", "Usage: aniloom providers list [--json]")
	asJSON := flags.Bool("json", false, "write machine-readable JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("providers list accepts only --json")
	}
	rows, err := a.providerRows(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return a.providerJSON(rows)
	}
	for _, row := range rows {
		fmt.Fprintf(a.out, "%s\t%s\t%s\n", row.ID, tui.SingleLine(row.Name), tui.SingleLine(row.Status))
	}
	return nil
}

func (a App) providerRows(ctx context.Context) ([]providerRow, error) {
	var rows []providerRow
	for _, p := range a.registry.Providers() {
		rows = append(rows, a.builtinRow(ctx, p))
	}
	store, err := a.providerStore()
	if err != nil {
		return rows, err
	}
	ids, err := store.IDs()
	if err != nil {
		return rows, err
	}
	for _, id := range ids {
		item, err := store.Info(id)
		if err != nil {
			rows = append(rows, providerRow{Metadata: provider.Metadata{ID: id}, Status: "invalid: " + err.Error()})
			continue
		}
		rows = append(rows, providerRow{Metadata: item.Metadata, Status: installedStatus(item)})
	}
	return rows, nil
}

func (a App) providerChecks(ctx context.Context) ([]check, error) {
	rows, err := a.providerRows(ctx)
	checks := make([]check, 0, len(rows))
	for _, row := range rows {
		if strings.HasPrefix(row.Status, "invalid: ") {
			err = errors.Join(err, fmt.Errorf("invalid installed provider %q", row.ID))
		}
		checks = append(checks, check{row.ID, row.Status})
	}
	return checks, err
}
