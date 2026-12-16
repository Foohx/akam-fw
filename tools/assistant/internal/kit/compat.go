package kit

import "fmt"

// MinFirmware is the oldest firmware release this assistant accepts: the listing ignores older releases and an
// explicit --version below it is refused. The other direction (a firmware newer than this assistant) is covered by
// the kit_format of the kit (SupportedKitFormats), which tells the user to update the assistant.
const MinFirmware = "0.1.0"

// CheckFirmwareVersion refuses a firmware version older than MinFirmware.
func CheckFirmwareVersion(ver string) error {
	c, ok := CompareVersions(ver, MinFirmware)
	if ok && c < 0 {
		return fmt.Errorf("firmware %s is older than the oldest this assistant supports (%s): use a newer firmware release, or an older assistant", ver, MinFirmware)
	}
	return nil
}
