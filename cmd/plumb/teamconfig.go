package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/akyrey/plumb/examples"
	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/configsource"
	"github.com/akyrey/plumb/internal/personal"
)

// teamConfig is the team config plumb starts with.
type teamConfig struct {
	prepared configsource.Prepared
	cfg      *config.Config
	// pinned is set when --config or $PLUMB_CONFIG chose the folder.
	pinned bool
	// startErr says why the chosen source could not be used, when plumb
	// fell back to its own team config.
	startErr string
}

// pinnedConfigDir is the folder --config or $PLUMB_CONFIG names, if any.
func pinnedConfigDir(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	return os.Getenv(configEnvVar)
}

// newSourceManager keeps plumb's team config and clones next to the
// personal store at dbPath.
func newSourceManager(store *personal.Store, dbPath string) *configsource.Manager {
	return configsource.NewManager(filepath.Dir(dbPath), store, examples.TeamConfig(), configsource.Git{})
}

// openTeamConfig loads the team config to start with: the folder of
// --config or $PLUMB_CONFIG (an error if it is unusable), else the source
// the user chose in the UI, else legacyDir (the folder the desktop app
// remembered before sources existed), else plumb's own team config, made
// from the example the first time. A chosen source that cannot be used
// gives way to plumb's own, so the UI can still start and fix it. pull
// fetches the latest commit of a git source.
func openTeamConfig(ctx context.Context, mgr *configsource.Manager, flagValue, legacyDir string, pull bool) (teamConfig, error) {
	if tc, ok, err := openPinned(flagValue); ok {
		return tc, err
	}
	src, err := chosenSource(ctx, mgr, legacyDir)
	if err == nil {
		var tc teamConfig
		if tc, err = prepare(ctx, mgr, src, pull); err == nil {
			return tc, nil
		}
		if src.Kind == configsource.KindManaged {
			return teamConfig{}, fmt.Errorf("plumb's team config in %s: %w", mgr.ManagedDir(), err)
		}
		err = fmt.Errorf("%s: %w", src.Describe(), err)
	}
	slog.Warn("using plumb's own team config instead of the chosen one", "err", err)
	tc, ferr := prepare(ctx, mgr, configsource.Managed(), false)
	if ferr != nil {
		return teamConfig{}, fmt.Errorf("%w (and plumb's own team config in %s: %v)", err, mgr.ManagedDir(), ferr)
	}
	tc.startErr = err.Error()
	return tc, nil
}

// openPinned loads the folder of --config or $PLUMB_CONFIG; ok is false
// when neither is set. It needs no personal store, so a wrong folder is
// reported before anything is created.
func openPinned(flagValue string) (tc teamConfig, ok bool, err error) {
	dir := pinnedConfigDir(flagValue)
	if dir == "" {
		return teamConfig{}, false, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return teamConfig{}, true, fmt.Errorf("resolve config dir %q: %w", dir, err)
	}
	cfg, err := config.Load(abs)
	if err != nil {
		return teamConfig{}, true, err
	}
	src := configsource.Folder(abs)
	return teamConfig{prepared: configsource.Prepared{Source: src, Dir: abs}, cfg: cfg, pinned: true}, true, nil
}

// chosenSource is the source saved in the personal store. Without one, a
// legacyDir becomes the saved source; otherwise it is plumb's own.
func chosenSource(ctx context.Context, mgr *configsource.Manager, legacyDir string) (configsource.Source, error) {
	src, ok, err := mgr.Chosen(ctx)
	if err != nil || ok {
		return src, err
	}
	if legacyDir == "" {
		return configsource.Managed(), nil
	}
	src, err = configsource.Folder(legacyDir).Normalize()
	if err != nil {
		return configsource.Source{}, err
	}
	if err := mgr.Remember(ctx, src); err != nil {
		slog.Warn("could not save the team config folder as the source", "err", err)
	}
	return src, nil
}

func prepare(ctx context.Context, mgr *configsource.Manager, src configsource.Source, pull bool) (teamConfig, error) {
	p, err := mgr.Prepare(ctx, src, pull)
	if err != nil {
		return teamConfig{}, err
	}
	if p.SyncError != "" {
		slog.Warn("could not pull the team config, using the last copy", "source", src.Describe(), "err", p.SyncError)
	}
	cfg, err := config.Load(p.Dir)
	if err != nil {
		return teamConfig{}, err
	}
	return teamConfig{prepared: p, cfg: cfg}, nil
}
