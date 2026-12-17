package update

import "errors"

// Restart is not possible in place on Windows; the new version runs at the next start.
func Restart(exe string) error {
	return errors.New("updated; restart pullwick to run the new version")
}
