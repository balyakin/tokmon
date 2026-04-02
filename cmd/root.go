package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	dbPath string
)

var rootCmd = &cobra.Command{
	Use:   "tokmon",
	Short: "Transparent local token monitor for Anthropic/OpenAI",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runProxy(cmd, args)
	},
}

func Execute() int {
	if err := rootCmd.Execute(); err != nil {
		var coded *ExitError
		if errors.As(err, &coded) {
			if coded.Message != "" {
				fmt.Fprintln(os.Stderr, coded.Message)
			}
			return coded.Code
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func init() {
	rootCmd.PersistentFlags().StringVar(&dbPath, "db", defaultDBPath(), "path to sqlite database")
	rootCmd.AddCommand(newProxyCommand())
	rootCmd.AddCommand(newDashboardCommand())
	rootCmd.AddCommand(newStatsCommand())
	rootCmd.AddCommand(newSetupCommand())
	rootCmd.AddCommand(newExportCommand())
	rootCmd.AddCommand(newPruneCommand())
}
