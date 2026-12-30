package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"github.com/SeltikHD/AniLoom/internal/provider"
	"github.com/SeltikHD/AniLoom/internal/provider/builtin"
	"github.com/SeltikHD/AniLoom/internal/tui"
)

func libraryRoots(config string) []string {
	if raw := os.Getenv("ANILOOM_LIBRARY_DIRS"); raw != "" {
		return filepath.SplitList(raw)
	}
	if config == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(config, "aniloom", "library-roots.json"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var roots []string
	if json.NewDecoder(io.LimitReader(f, 32<<10)).Decode(&roots) != nil {
		return nil
	}
	return roots
}

func (a *App) configureLibrary(ctx context.Context) error {
	if os.Getenv("ANILOOM_LIBRARY_DIRS") != "" {
		return errors.New(tr("ANILOOM_LIBRARY_DIRS overrides saved folders for this session.", "ANILOOM_LIBRARY_DIRS substitui as pastas salvas nesta sessão."))
	}
	p, _ := a.builtins.Find("local")
	local := p.(builtin.Local)
	label := fmt.Sprintf(tr("Media folders (%c between paths, empty to clear)", "Pastas de mídia (%c entre caminhos, vazio para limpar)"), os.PathListSeparator)
	value, err := providerInputDefault(label, strings.Join(local.Roots, string(os.PathListSeparator)))
	if err != nil {
		return err
	}
	local.Roots = nil
	for _, raw := range filepath.SplitList(value) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, "~\\") {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			raw = filepath.Join(home, strings.TrimLeft(raw[1:], "/\\"))
		}
		root, err := filepath.Abs(raw)
		if err != nil {
			return err
		}
		if !slices.Contains(local.Roots, root) {
			local.Roots = append(local.Roots, root)
		}
	}
	if len(local.Roots) > 0 {
		if err := local.Health(ctx); err != nil {
			return err
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	data, err := json.Marshal(local.Roots)
	if err != nil {
		return err
	}
	if err := writePrivateFile(filepath.Join(dir, "aniloom", "library-roots.json"), string(data)); err != nil {
		return err
	}
	providers := a.builtins.Providers()
	for i, p := range providers {
		if p.Metadata().ID == "local" {
			providers[i] = local
			break
		}
	}
	a.builtins = provider.NewRegistry(providers...)
	return nil
}

func confirmSetup(title, detail string) (bool, error) {
	var yes bool
	form := huh.NewConfirm().Title(title).Description(detail).Value(&yes)
	err := tui.RunClean(tui.SingleFieldForm(form).Run)
	return yes, err
}

func (a *App) setup(ctx context.Context) (bool, error) {
	var notice string
	for {
		opts := tui.PickOptions{Breadcrumb: "Start Here", Notice: notice, Panel: &tui.PickPanel{
			Title: tr("Choose how to watch", "Escolha como assistir"), Lines: []string{
				tr("AniList finds titles and metadata.", "O AniList encontra títulos e informações."),
				tr("Local Library plays your files in MPV.", "A biblioteca local reproduz seus arquivos no MPV."),
				tr("Approved media providers play supported streams.", "Provedores aprovados reproduzem mídias compatíveis."),
				tr("Official browser links open in your browser.", "Links oficiais são abertos no navegador."),
			},
		}}
		i, err := tui.PickLabels([]string{
			tr("Configure Local Library", "Configurar biblioteca local"), tr("Browse Local Library", "Explorar biblioteca local"),
			tr("Manage providers and repositories", "Gerenciar provedores e repositórios"),
			tr("Configure Stremio addon", "Configurar complemento Stremio"),
			tr("AniList account setup", "Configurar conta do AniList"),
			tr("Playback preferences", "Preferências de reprodução"),
		}, opts)
		if err != nil {
			return false, err
		}
		switch i {
		case 0:
			err = a.configureLibrary(ctx)
			if err == nil {
				notice = tr("Local folders saved.", "Pastas locais salvas.")
				continue
			}
		case 1:
			local, _ := a.builtins.Find("local")
			err = local.(builtin.Local).Health(ctx)
			if err == nil {
				return true, nil
			}
		case 2:
			err = a.manageProviders(ctx)
		case 3:
			err = a.configureAddon(ctx)
		case 4:
			_, err = tui.PickLabels([]string{tr("Back", "Voltar")}, tui.PickOptions{Breadcrumb: "AniList Account", Panel: &tui.PickPanel{
				Title: tr("Optional AniList account", "Conta opcional do AniList"), Lines: []string{
					tr("Register a client with the AniList PIN redirect.", "Registre um cliente com o redirecionamento PIN do AniList."),
					"ANILOOM_ANILIST_CLIENT_ID",
					"aniloom anilist auth-url",
					"aniloom anilist login",
				},
			}})
		case 5:
			err = a.preferenceScreen()
		}
		if errors.Is(err, tui.ErrPickCancelled) {
			return false, err
		}
		notice = providerNotice(err)
	}
}

func (a App) configureAddon(ctx context.Context) error {
	id, err := providerInput(tr("Addon ID", "ID do complemento"))
	if err != nil || id == "" {
		return err
	}
	manifest, err := providerInput(tr("HTTPS manifest.json URL", "URL HTTPS do manifest.json"))
	if err != nil || manifest == "" {
		return err
	}
	values, err := providerInput(tr("Approved playback origins (space separated)", "Origens de reprodução aprovadas (separadas por espaços)"))
	if err != nil {
		return err
	}
	origins := strings.Fields(values)
	yes, err := confirmSetup(tr("Approve addon endpoints", "Aprovar endereços do complemento"), manifest+"\n"+strings.Join(origins, "\n"))
	if err != nil || !yes {
		return err
	}
	args := append([]string{"add", id, manifest}, origins...)
	return runSetupWork(ctx, tr("Checking addon…", "Verificando complemento…"), func(ctx context.Context) error { return a.addonCommand(ctx, append(args, "--approve")) })
}

func runSetupWork(ctx context.Context, title string, work func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	if err := tui.RunLoading(title, func() { done <- work(ctx) }); err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	default:
		return tui.ErrPickBack
	}
}
