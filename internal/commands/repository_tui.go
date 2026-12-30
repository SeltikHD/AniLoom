package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"aniloom.local/aniloom/internal/provider"
	"aniloom.local/aniloom/internal/provider/repository"
	"aniloom.local/aniloom/internal/tui"
	"charm.land/huh/v2"
)

func (a App) browseRepositories(ctx context.Context, store provider.Store) error {
	catalog := repository.Catalog{Store: store}
	var notice string
	for {
		repos, err := catalog.List()
		if err != nil {
			return err
		}
		if len(repos) == 0 {
			return errors.New(tr("No repositories configured. Use aniloom providers repos add.", "Nenhum repositório configurado. Use aniloom providers repos add."))
		}
		rows := []tui.PickItem{{Label: tr("Refresh indexes", "Atualizar índices")}}
		for _, repo := range repos {
			rows = append(rows, tui.PickItem{Label: tui.SingleLine(repo.Name), Details: fmt.Sprintf("%s · %d", repo.ID, len(repo.Providers))})
		}
		i, err := tui.Pick(rows, tui.PickOptions{Breadcrumb: "Providers > Repositories", Notice: notice})
		if err != nil {
			return err
		}
		if i == 0 {
			err = catalog.Refresh(ctx)
		} else {
			err = a.browseRepository(ctx, catalog, repos[i-1])
		}
		if errors.Is(err, tui.ErrPickCancelled) {
			return err
		}
		notice = providerNotice(err)
	}
}

func (a App) browseRepository(ctx context.Context, catalog repository.Catalog, repo repository.Snapshot) error {
	if len(repo.Providers) == 0 {
		return errors.New(tr("This repository has no packages.", "Este repositório não tem pacotes."))
	}
	var notice string
	for {
		rows := make([]tui.PickItem, 0, len(repo.Providers))
		actions := make([]string, 0, len(repo.Providers))
		for _, record := range repo.Providers {
			status, action := tr("Available", "Disponível"), "install"
			if installed, err := catalog.Store.Info(record.ID); err == nil {
				status, action = installedStatus(installed), ""
				if installed.Repository == repo.ID && record.Version != installed.Version {
					status = fmt.Sprintf("%s · %s → %s", tr("Update available", "Atualização disponível"), installed.Version, record.Version)
					action = "update"
				}
			}
			if record.SDKVersion != provider.SDKVersion {
				status, action = tr("Unsupported SDK", "SDK incompatível"), ""
			}
			rows = append(rows, tui.PickItem{Label: tui.SingleLine(record.Name), Details: tui.SingleLine(record.Version + " · " + status)})
			actions = append(actions, action)
		}
		index, err := tui.Pick(rows, tui.PickOptions{Breadcrumb: "Providers > Packages", Context: tui.SingleLine(repo.Name), Notice: notice})
		if err != nil {
			return err
		}
		record, action := repo.Providers[index], actions[index]
		info := []string{tui.SingleLine(record.Description), tui.SingleLine(record.Author),
			fmt.Sprintf("SDK %d · %s", record.SDKVersion, tui.SingleLine(record.Version)),
			tr("Declared permissions: ", "Permissões declaradas: ") + tui.SingleLine(strings.Join(record.Permissions, ", "))}
		if action == "" {
			_, err := tui.PickLabels([]string{tr("Back", "Voltar")}, tui.PickOptions{Breadcrumb: "Providers > Package",
				Panel: &tui.PickPanel{Title: tui.SingleLine(record.Name), Lines: info}})
			if errors.Is(err, tui.ErrPickCancelled) {
				return err
			}
			continue
		}
		var yes bool
		verb := tr("Install disabled package", "Instalar pacote desativado")
		if action == "update" {
			verb = tr("Update package", "Atualizar pacote")
		}
		confirm := huh.NewConfirm().Title(verb + " · " + tui.SingleLine(record.Name)).Description(strings.Join(info, "\n")).Value(&yes)
		if err = tui.RunClean(tui.SingleFieldForm(confirm).Run); err == nil && yes {
			id := repo.ID + "/" + record.ID
			if action == "update" {
				id = record.ID
			}
			_, err = catalog.Install(ctx, id, action == "update")
			if err == nil {
				notice = tr("Package saved. Review and approve changes in Providers.", "Pacote salvo. Revise e aprove as alterações em Provedores.")
				continue
			}
		}
		notice = providerNotice(err)
	}
}
