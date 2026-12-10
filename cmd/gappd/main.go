package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/gappd-dev/gappd/internal/config"
	"github.com/gappd-dev/gappd/internal/db"
	"github.com/spf13/cobra"
)

func main() {
	if err := rootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "gappd",
		Short: "Backend for the Gappd desktop app",
	}
	root.AddCommand(appCmd(), mcpCmd(), selectedFixtureCmd(), meetingDocumentCmd())
	return root
}

func loadStore() (config.Config, *db.DB, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, nil, fmt.Errorf("load config: %w", err)
	}
	store, err := openDB(cfg)
	if err != nil {
		return cfg, nil, err
	}
	return cfg, store, nil
}

func openDB(cfg config.Config) (*db.DB, error) {
	if err := prepareStoreDirectory(cfg.DBPath); err != nil {
		return nil, err
	}
	store, err := db.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	if err := store.Init(); err != nil {
		store.Close()
		return nil, err
	}
	if err := secureManagedStore(cfg.DBPath); err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}

func cmdContext() context.Context {
	return context.Background()
}

func writeJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
