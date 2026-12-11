package meet

import (
	"fmt"
	"time"
)

// halfHourZones maps the offsets that are not whole hours to a zone that has them all year
var halfHourZones = map[int]string{
	-210: "America/St_Johns", 210: "Asia/Tehran", 270: "Asia/Kabul", 330: "Asia/Kolkata", 345: "Asia/Kathmandu",
	390: "Asia/Yangon", 570: "Australia/Darwin", 630: "Australia/Adelaide", 765: "Pacific/Chatham",
}

// deviceZone is the zone to remember for a device: the IANA name when it is known, otherwise a zone with the offset from UTC
// The offset is in minutes east of UTC, empty means that nothing usable was sent
func deviceZone(name string, offsetMin *int) string {
	if name != "" {
		if _, err := time.LoadLocation(name); err == nil {
			return name
		}
	}
	if offsetMin == nil || *offsetMin < -12*60 || *offsetMin > 14*60 {
		return ""
	}
	if z, ok := halfHourZones[*offsetMin]; ok {
		return z
	}
	if *offsetMin%60 != 0 {
		return ""
	}
	h := *offsetMin / 60
	switch {
	case h == 0:
		return "UTC"
	case h > 0: // the Etc zones have the sign of POSIX, Etc/GMT-3 is UTC+3
		return fmt.Sprintf("Etc/GMT-%d", h)
	}
	return fmt.Sprintf("Etc/GMT+%d", -h)
}
