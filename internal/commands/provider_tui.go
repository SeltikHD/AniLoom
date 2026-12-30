package commands

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"charm.land/huh/v2"
	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/tui"
)

var tr = tui.InterfaceText

func providerInput(title string) (string, error) {
	return providerInputDefault(title, "")
}

func providerInputDefault(title, value string) (string, error) {
	field := huh.NewInput().Title(title).Value(&value)
	err := tui.RunClean(tui.SingleFieldForm(field).Run)
	return strings.TrimSpace(value), err
}

func (a App) manageProviders(ctx context.Context) error {
	store, err := a.providerStore()
	if err != nil {
		return err
	}
	var notice string
	for ctx.Err() == nil {
		rows, err := a.providerRows(ctx)
		if err != nil {
			return err
		}
		items := []tui.PickItem{{Label: tr("Install local package", "Instalar pacote local")}, {Label: tr("Browse repositories", "Explorar repositórios")}}
		for _, row := range rows {
			name := row.Name
			if name == "" {
				name = row.ID
			}
			items = append(items, tui.PickItem{Label: tui.SingleLine(name), Details: tui.SingleLine(row.Status)})
		}
		index, err := tui.Pick(items, tui.PickOptions{Breadcrumb: "Providers", Context: tui.SingleLine(notice)})
		if err != nil {
			return err
		}
		if index == 0 {
			path, err := providerInput(tr("Local package directory", "Pasta do pacote local"))
			if err == nil && path != "" {
				_, err = store.Add(path)
			}
			notice = providerNotice(err)
			continue
		}
		if index == 1 {
			err = a.browseRepositories(ctx, store)
		} else {
			err = a.manageProvider(ctx, store, rows[index-2])
		}
		if errors.Is(err, tui.ErrPickCancelled) {
			return err
		}
		notice = providerNotice(err)
	}
	return ctx.Err()
}

func providerNotice(err error) string {
	if err == nil || errors.Is(err, tui.ErrPickBack) || errors.Is(err, huh.ErrUserAborted) {
		return ""
	}
	return err.Error()
}

func (a App) manageProvider(ctx context.Context, store provider.Store, row providerRow) error {
	lines := []string{row.ID, tui.SingleLine(row.Status)}
	for _, capability := range row.Capabilities {
		lines = append(lines, string(capability))
	}
	if len(row.Languages) > 0 {
		lines = append(lines, strings.Join(row.Languages, ", "))
	}
	opts := tui.PickOptions{Breadcrumb: "Providers > Details", Panel: &tui.PickPanel{
		Label: tr("Provider", "Provedor"), Title: tui.SingleLine(row.Name), Lines: lines,
	}}
	if _, builtin := a.builtins.Find(row.ID); builtin || row.Status == "approved addon" {
		if row.Status == "approved addon" {
			for _, cfg := range a.addonConfigs() {
				if "stremio-"+cfg.ID != row.ID {
					continue
				}
				opts.Panel.Lines = append(opts.Panel.Lines, tui.SingleLine(cfg.Manifest))
				for _, origin := range cfg.PlaybackOrigins {
					opts.Panel.Lines = append(opts.Panel.Lines, tui.SingleLine(origin))
				}
				break
			}
		}
		_, err := tui.PickLabels([]string{tr("Back", "Voltar")}, opts)
		return err
	}
	item, err := store.Info(row.ID)
	remove := tr("Remove package", "Remover pacote")
	check := tr("Check health", "Verificar disponibilidade")
	priority := tr("Set priority", "Definir prioridade")
	approve := tr("Approve displayed permissions and enable", "Aprovar permissões exibidas e ativar")
	disable := tr("Disable and revoke approval", "Desativar e revogar aprovação")
	actions := []string{remove}
	if err == nil {
		opts.Panel.Lines = append(lines, tui.SingleLine(item.Version+" · "+item.Author),
			tui.SingleLine(item.Description), fmt.Sprintf(tr("Priority: %d", "Prioridade: %d"), item.Priority))
		if len(item.Permissions) == 0 {
			opts.Panel.Lines = append(opts.Panel.Lines, tr("Host permissions: none", "Permissões do host: nenhuma"))
		}
		for _, origin := range item.NetworkOrigins {
			opts.Panel.Lines = append(opts.Panel.Lines, "GET "+tui.SingleLine(origin))
		}
		for _, origin := range item.PlaybackOrigins {
			opts.Panel.Lines = append(opts.Panel.Lines, tr("Playback: ", "Reprodução: ")+tui.SingleLine(origin))
		}
		actions = []string{priority, remove}
		if item.Approved {
			actions = append([]string{check, disable}, actions...)
		} else {
			// Confirmation displays the full manifest, including origins that
			// might not fit in the details panel in a small terminal.
			actions = append([]string{approve}, actions...)
		}
	}
	index, err := tui.PickLabels(actions, opts)
	if err != nil {
		return err
	}
	switch actions[index] {
	case remove, approve:
		var yes bool
		action := actions[index]
		confirm := huh.NewConfirm().Title(action).Value(&yes)
		if action == approve {
			confirm.Description(strings.Join(opts.Panel.Lines, "\n"))
		}
		if err := tui.RunClean(tui.SingleFieldForm(confirm).Run); err != nil || !yes {
			return err
		}
		if action == remove {
			return store.Remove(row.ID)
		}
		if err := requireRemoteIsolation(item); err != nil {
			return err
		}
		return store.ApproveReviewed(row.ID, item.Fingerprint)
	case disable:
		return store.Disable(row.ID)
	case check:
		_, err := tui.PickLabels([]string{tui.SingleLine(packageHealth(ctx, store, row.Metadata))}, opts)
		return err
	case priority:
		value, err := providerInput(tr("Priority (-99 to 99, higher is first)", "Prioridade (-99 a 99, maior vem primeiro)"))
		if err != nil {
			return err
		}
		number, err := strconv.Atoi(value)
		if err != nil {
			return errors.New(tr("Priority must be an integer.", "A prioridade deve ser um número inteiro."))
		}
		return store.SetPriority(row.ID, number)
	}
	return nil
}
