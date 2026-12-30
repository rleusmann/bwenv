package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/rleusmann/bwenv/internal/config"
)

// Both templates are valid and inert: they load nothing until the
// placeholder examples are uncommented and adapted.
const localConfigTemplate = `# bwenv.yaml — secret references for this project.
# Contains only item references, never values — safe to commit.
# Auto-load in the terminal: run ` + "`bwenv allow`" + ` once in this directory.
#
# To activate an entry: uncomment the example and remove "secrets: []".
#
# secrets:
#   # Single secret: item name (or item_id:) + field.
#   - env: DATABASE_URL
#     item: "my-item"              # exact item name in the vault
#     field: password              # uri | username | password | <custom-field>
#
#   # Bulk: every custom field of all items in a folder → env var of the same name.
#   - from:
#       folder: "dev-env"
#     strategy: field-name-as-env

version: 1
secrets: []
`

const globalConfigTemplate = `# Global bwenv config — secrets that should be available in EVERY shell
# (loaded once at shell init, not per directory).
# Contains only item references, never values.
#
# To activate an entry: uncomment the example and remove "global: []".
#
# global:
#   - env: GITHUB_TOKEN
#     item: "my-item"              # exact item name in the vault (or item_id:)
#     field: password              # uri | username | password | <custom-field>

version: 1
global: []
`

func newInitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create a config with placeholders (./bwenv.yaml or --global)",
		RunE: func(cmd *cobra.Command, args []string) error {
			global, _ := cmd.Flags().GetBool("global")

			var path, template string
			if global {
				p, err := config.GlobalPath()
				if err != nil {
					return err
				}
				path, template = p, globalConfigTemplate
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					return err
				}
			} else {
				cwd, err := os.Getwd()
				if err != nil {
					return err
				}
				path, template = filepath.Join(cwd, config.FileName), localConfigTemplate
			}

			if _, err := os.Stat(path); err == nil {
				return fmt.Errorf("%s already exists — nothing overwritten", path)
			}
			if err := os.WriteFile(path, []byte(template), 0o600); err != nil {
				return err
			}

			cmd.Printf("created: %s\n", path)
			if global {
				cmd.Println("Uncomment entries under global: — they are loaded at shell init (hook) or via `bwenv export --global`.")
			} else {
				cmd.Println("Uncomment entries under secrets:; enable auto-load with `bwenv allow`.")
			}
			return nil
		},
	}
	cmd.Flags().Bool("global", false, "create the global config (~/.config/bwenv/config.yaml) instead of ./bwenv.yaml")
	return cmd
}
