package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/joho/godotenv"
	"github.com/skeletg/skelet/apps/backend/core/cmd/cli/commands"
	pluginhost "github.com/skeletg/skelet/apps/backend/core/internal/plugin"
	"github.com/spf13/cobra"

	_ "github.com/skeletg/skelet/apps/backend/core/plugins/firstparty" // the same set cmd/server ships, so `skelet cli config list|set` sees every plugin's config paths and permissions
)

var rootCmd = &cobra.Command{
	Use:   "skelet",
	Short: "Skelet CLI",
}

func main() {
	// No .env is the usual case outside dev. One that is there and cannot be read is worth a line, since every setting it holds is then missing
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "skelet: .env not loaded:", err)
	}

	pluginhost.Install()

	rootCmd.AddCommand(commands.AdminCmd)
	rootCmd.AddCommand(commands.RoleCmd)
	rootCmd.AddCommand(commands.IntegrationCmd)
	rootCmd.AddCommand(commands.ConfigCmd)
	rootCmd.AddCommand(commands.PluginCmd)
	rootCmd.AddCommand(commands.CustomerCmd)
	rootCmd.AddCommand(commands.SignalsCmd)
	rootCmd.AddCommand(commands.TrackingCmd)
	rootCmd.AddCommand(commands.DataCmd)
	rootCmd.AddCommand(commands.DevResetCmd)
	rootCmd.AddCommand(commands.DevStoreDemoCmd)
	rootCmd.AddCommand(commands.MediaOrphansCmd)
	rootCmd.AddCommand(commands.MediaMigrateCmd)
	rootCmd.AddCommand(commands.DataPatchCmd)
	rootCmd.AddCommand(commands.MigrateCmd)
	rootCmd.AddCommand(commands.SearchCmd)
	rootCmd.AddCommand(commands.URLRewriteCmd)
	rootCmd.AddCommand(commands.InventoryCmd)
	rootCmd.AddCommand(commands.ReviewsCmd)
	rootCmd.AddCommand(commands.JobCmd)
	rootCmd.AddCommand(commands.OutboxCmd)
	rootCmd.AddCommand(commands.KeysCmd)

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
