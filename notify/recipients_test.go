package notify

import "testing"

func TestValidRecipients(t *testing.T) {
	tests := []struct {
		name string
		in   []Identity
		want []Identity
	}{
		{
			name: "nil is nil",
			in:   nil,
			want: nil,
		},
		{
			name: "drops empty user id",
			in:   []Identity{{UserID: ""}, {UserID: "user:1"}},
			want: []Identity{{UserID: "user:1"}},
		},
		{
			name: "dedupes on user id",
			in: []Identity{
				{UserID: "user:1", Label: "Ada"},
				{UserID: "user:1", Label: "Ada (again)"},
				{UserID: "user:2"},
			},
			want: []Identity{
				{UserID: "user:1", Label: "Ada"},
				{UserID: "user:2"},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := validRecipients(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d recipients, want %d: %+v", len(got), len(tc.want), got)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("recipient[%d] = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}
