package remotestorage

import "github.com/rclone/rclone/fs"

// configInputSensitive is fs.ConfigInputSensitive, which rclone gained after
// v1.76. test/upstream-sync.sh swaps in the real one where rclone has it.
func configInputSensitive(state string, name string, help string) (*fs.ConfigOut, error) {
	out, err := fs.ConfigInput(state, name, help)
	out.Option.Sensitive = true
	return out, err
}
