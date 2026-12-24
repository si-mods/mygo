//go:build darwin && !ios

package darwin

import "testing"

func TestPlanSetFullScreen(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		want, hasStyle, visible, onShow bool
		wantOnShow, wantToggle          bool
	}{
		{"hidden enter defers", true, false, false, false, true, false},
		{"hidden enter stays deferred", true, false, false, true, true, false},
		{"hidden cancel clears deferred", false, false, false, true, false, false},
		{"hidden leave stays off", false, false, false, false, false, false},
		{"visible enter toggles", true, false, true, false, false, true},
		{"visible leave toggles", false, true, true, false, false, true},
		{"visible already full screen", true, true, true, false, false, false},
		{"visible already normal", false, false, true, false, false, false},
		{"visible cancel pending clears without toggle", false, false, true, true, false, false},
		{"visible enter while pending keeps pending", true, false, true, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotOnShow, gotToggle := planSetFullScreen(tc.want, tc.hasStyle, tc.visible, tc.onShow)
			if gotOnShow != tc.wantOnShow || gotToggle != tc.wantToggle {
				t.Errorf("planSetFullScreen(%v,%v,%v,%v) = (%v, %v), want (%v, %v)",
					tc.want, tc.hasStyle, tc.visible, tc.onShow, gotOnShow, gotToggle, tc.wantOnShow, tc.wantToggle)
			}
		})
	}
}
