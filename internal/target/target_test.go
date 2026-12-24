package target

import "testing"

func TestChangeStatusString(t *testing.T) {
	tests := []struct {
		status ChangeStatus
		want   string
	}{
		{StatusUnchanged, "unchanged"},
		{StatusNew, "new"},
		{StatusModified, "modified"},
		{StatusConflict, "conflict"},
	}

	for _, tc := range tests {
		if got := tc.status.String(); got != tc.want {
			t.Errorf("%d.String() = %q, want %q", tc.status, got, tc.want)
		}
	}
}
