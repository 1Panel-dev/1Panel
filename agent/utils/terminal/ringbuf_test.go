package terminal

import "testing"

func TestRingBufferReadFromBoundary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		writes []string
		cursor uint64
		want   string
		next   uint64
		lost   bool
	}{
		{"initial output", []string{"ONE\n"}, 0, "ONE\n", 4, false},
		{"live cursor at oldest", []string{"old-old!", "ONE\nTWO\n"}, 8, "ONE\nTWO\n", 16, false},
		{"overwritten cursor", []string{"xxPART\nLAST\n"}, 0, "LAST\n", 12, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &ringBuffer{buf: make([]byte, 8)}
			for _, chunk := range tc.writes {
				_, _ = r.Write([]byte(chunk))
			}
			got, next, lost := r.ReadFrom(tc.cursor)
			if string(got) != tc.want || next != tc.next || lost != tc.lost {
				t.Fatalf("ReadFrom(%d) = %q, %d, %v; want %q, %d, %v", tc.cursor, got, next, lost, tc.want, tc.next, tc.lost)
			}
		})
	}
}

func TestRingBufferReadFromAcrossMultipleWraps(t *testing.T) {
	r := &ringBuffer{buf: make([]byte, 8)}
	_, _ = r.Write([]byte("!"))
	_, cursor, _ := r.ReadFrom(0)
	for _, chunk := range []string{"AAA\nBBB\n", "CCC\nDDD\n", "EEE\nFFF\n"} {
		_, _ = r.Write([]byte(chunk))
		got, next, lost := r.ReadFrom(cursor)
		if string(got) != chunk || next != cursor+uint64(len(chunk)) || lost {
			t.Fatalf("ReadFrom(%d) = %q, %d, %v; want %q without loss", cursor, got, next, lost, chunk)
		}
		cursor = next
	}
}
