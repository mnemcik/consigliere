package sync

import "testing"

func TestCompareVersions(t *testing.T) {
	const built = "v2.15.2-1-g7859ad4"
	for _, c := range []struct {
		cg, recorded, config string
		want                 Order
		version              string
	}{
		{"2.10.0", "2.15.2", "2.15.2", OrderOlder, "2.15.2"},
		{"2.9.0", "2.10.0", "2.10.0", OrderOlder, "2.10.0"},
		{"v2.15.1", "2.15.2", "", OrderOlder, "2.15.2"},
		{"2.15.2", "2.15.2", "2.15.2", OrderSame, "2.15.2"},
		{"v2.15.2", "2.15.2", "1.0.0", OrderSame, "2.15.2"},
		{"2.16.0", "2.15.2", "2.15.2", OrderNewer, "2.15.2"},
		{"10.0.0", "9.9.9", "9.9.9", OrderNewer, "9.9.9"},
		// Without a record, .cg.json decides.
		{"2.10.0", "", "2.15.2", OrderOlder, "2.15.2"},
		{"2.16.0", "", "2.15.2", OrderNewer, "2.15.2"},
		// The higher one of two counts, also beside an odd record.
		{"2.12.0", "2.10.0", "2.15.2", OrderOlder, "2.15.2"},
		{"2.12.0", "2.16.0", "2.15.2", OrderOlder, "2.16.0"},
		{"2.12.0", "dev", "2.15.2", OrderOlder, "2.15.2"},
		// An odd one in .cg.json doesn't.
		{"2.16.0", "2.15.2", "dev", OrderNewer, "2.15.2"},
		{"2.16.0", "2.15.2", "", OrderNewer, "2.15.2"},
		// No order.
		{"dev", "2.15.2", "2.15.2", OrderUnknown, "2.15.2"},
		{"dev", "dev", "dev", OrderUnknown, "dev"},
		{built, "2.15.2", "2.15.2", OrderUnknown, "2.15.2"},
		{built, built, "2.15.2", OrderUnknown, built},
		{"2.16.0", built, "2.15.2", OrderUnknown, built},
		{"2.16.0-rc.1", "2.15.2", "2.15.2", OrderUnknown, "2.15.2"},
		{"2.16.0", "2.16.0-rc.1", "2.15.2", OrderUnknown, "2.16.0-rc.1"},
		{"2.16.0+x", "2.15.2", "2.15.2", OrderUnknown, "2.15.2"},
		{"2.16", "2.15.2", "2.15.2", OrderUnknown, "2.15.2"},
		{"2.16.0", "02.1.0", "", OrderUnknown, "02.1.0"},
		{"2.16.0", "2.123456789.0", "", OrderOlder, "2.123456789.0"},
		{"2.16.0", "2.1234567890.0", "", OrderUnknown, "2.1234567890.0"},
		{"2.16.0", "2.15.2", "2.1234567890.0", OrderNewer, "2.15.2"},
		{"2.16.0", "2.15.2\n", "", OrderUnknown, "2.15.2\n"},
		{"7859ad4", "2.15.2", "", OrderUnknown, "2.15.2"},
		{"2.16.0", "", "", OrderUnknown, ""},
		{"", "2.15.2", "", OrderUnknown, "2.15.2"},
	} {
		if got, version := CompareVersions(c.cg, c.recorded, c.config); got != c.want || version != c.version {
			t.Errorf("CompareVersions(%q, %q, %q) = %v, %q, want %v, %q", c.cg, c.recorded, c.config, got, version, c.want, c.version)
		}
	}
}
