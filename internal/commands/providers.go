package commands

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	providerjs "github.com/SeltikHD/AniLoom/internal/provider/js"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/provider/repository"
	"github.com/SeltikHD/AniLoom/internal/provider/stremio"
	"github.com/SeltikHD/AniLoom/internal/tui"
)

const providerUsage = `Usage: aniloom providers COMMAND

  list [--json]             List built-in and installed providers
  info ID                   Show capabilities or the installed manifest
  add DIRECTORY             Validate and install a local package
  remove ID                 Remove an installed package
  enable ID --approve       Approve the installed code and permissions
  disable ID                Revoke approval
  priority ID NUMBER        Set external provider priority (-99 to 99)
  repos list|add|remove|refresh
  search QUERY             Search configured repository indexes
  install [REPOSITORY/]ID  Download and validate a disabled provider
  update ID                Replace a repository provider and require approval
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
	for _, p := range a.builtins.Providers() {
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
	if action == "addons" {
		return a.addonCommand(ctx, args)
	}
	if action == "repos" {
		return a.repositoryCommand(ctx, args)
	}
	twoArgs := action == "enable" || action == "priority"
	if (twoArgs && len(args) != 2) || (!twoArgs && len(args) != 1) {
		return errors.New("check usage with aniloom providers --help")
	}
	id := args[0]
	if action == "info" {
		if p, ok := a.builtins.Find(id); ok {
			return a.providerJSON(a.builtinRow(ctx, p))
		}
		for _, cfg := range a.addonConfigs() {
			if "stremio-"+cfg.ID == id {
				return a.providerJSON(cfg)
			}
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
		item, err := store.Info(id)
		if err != nil {
			return err
		}
		if err := requireRemoteIsolation(item); err != nil {
			return err
		}
		if err := store.Approve(id); err != nil {
			return err
		}
		_, err = fmt.Fprintln(a.out, "Provider enabled for the approved code and permissions.")
		return err
	case "priority":
		priority, err := strconv.Atoi(args[1])
		if err != nil {
			return errors.New("priority must be an integer")
		}
		return store.SetPriority(id, priority)
	case "disable":
		return store.Disable(id)
	case "install", "update":
		m, err := (repository.Catalog{Store: store}).Install(ctx, id, action == "update")
		if err == nil {
			fmt.Fprintf(a.out, "%s %s. Check providers info %s before enabling.\n", m.ID, m.Version, m.ID)
		}
		return err
	case "search":
		list, err := (repository.Catalog{Store: store}).List()
		if err != nil {
			return err
		}
		for _, s := range list {
			for _, entry := range s.Providers {
				if strings.Contains(strings.ToLower(entry.ID+" "+entry.Name+" "+entry.Description), strings.ToLower(id)) {
					fmt.Fprintf(a.out, "%s/%s\t%s\t%s\n", s.ID, entry.ID, tui.SingleLine(entry.Name), tui.SingleLine(entry.Version))
				}
			}
		}
		return nil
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
		if err := requireRemoteIsolation(item); err != nil {
			return err.Error()
		}
		return "enabled"
	}
	if item.ApprovalRequired {
		return "approval required"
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
	for _, p := range a.builtins.Providers() {
		rows = append(rows, a.builtinRow(ctx, p))
	}
	for _, cfg := range a.addonConfigs() {
		if addon, err := stremio.New(cfg); err == nil {
			rows = append(rows, providerRow{Metadata: addon.Metadata(), Status: "approved addon"})
		}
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
	isolation, _ := providerjs.Isolation()
	checks := []check{{ID: "worker-isolation", Status: isolation}}
	for _, row := range rows {
		if strings.HasPrefix(row.Status, "invalid: ") {
			err = errors.Join(err, fmt.Errorf("invalid installed provider %q", row.ID))
		}
		status := row.Status
		if status == "enabled" {
			store, _ := a.providerStore()
			status = packageHealth(ctx, store, row.Metadata)
		}
		checks = append(checks, check{row.ID, status})
	}
	return checks, err
}

func packageHealth(ctx context.Context, store provider.Store, meta provider.Metadata) string {
	err := (providerjs.Package{Store: store, Info: meta}).Health(ctx)
	switch {
	case errors.Is(err, provider.ErrUnsupported):
		return "enabled; no health check"
	case err != nil:
		return "unavailable: " + err.Error()
	default:
		return "enabled; healthy"
	}
}

func (a App) activeRegistry() provider.Registry {
	type ranked struct {
		p        provider.Provider
		priority int
	}
	var rows []ranked
	for _, p := range a.builtins.Providers() {
		rows = append(rows, ranked{p: p})
	}
	if store, err := a.providerStore(); err == nil {
		ids, _ := store.IDs()
		for _, id := range ids {
			if item, err := store.Info(id); err == nil && item.Approved && requireRemoteIsolation(item) == nil {
				rows = append(rows, ranked{providerjs.Package{Store: store, Info: item.Metadata}, item.Priority})
			}
		}
	}
	for _, config := range a.addonConfigs() {
		if addon, err := stremio.New(config); err == nil && !slices.ContainsFunc(rows, func(row ranked) bool { return row.p.Metadata().ID == addon.Metadata().ID }) {
			rows = append(rows, ranked{p: addon})
		}
	}
	slices.SortStableFunc(rows, func(a, b ranked) int { return cmp.Compare(b.priority, a.priority) })
	providers := make([]provider.Provider, 0, len(rows))
	for _, row := range rows {
		providers = append(providers, row.p)
	}
	return provider.NewRegistry(providers...)
}

func (a App) repositoryCommand(ctx context.Context, args []string) error {
	store, err := a.providerStore()
	if err != nil {
		return err
	}
	catalog := repository.Catalog{Store: store}
	if len(args) == 1 {
		switch args[0] {
		case "list":
			rows, err := catalog.List()
			if err != nil {
				return err
			}
			for _, row := range rows {
				fmt.Fprintf(a.out, "%s\t%s\t%d providers\n", row.ID, tui.SingleLine(row.Name), len(row.Providers))
			}
			return nil
		case "refresh":
			return catalog.Refresh(ctx)
		}
	}
	if len(args) == 2 {
		switch args[0] {
		case "add":
			return catalog.Add(ctx, args[1])
		case "remove":
			return catalog.Remove(args[1])
		}
	}
	return errors.New("usage: aniloom providers repos list|add URL|remove ID|refresh")
}

func requireRemoteIsolation(item provider.Installed) error {
	if item.Repository != "" {
		if _, ok := providerjs.Isolation(); !ok {
			return errors.New("unavailable: repository providers require working Linux isolation")
		}
	}
	return nil
}
