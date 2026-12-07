package tunnel

import "testing"

func TestXrayBufferKB(t *testing.T) {
	for _, c := range []struct{ mem, want int }{{0, 64}, {128, 64}, {256, 128}, {512, 256}, {1024, 512}, {1964, 512}} {
		if got := xrayBufferKB(c.mem); got != c.want {
			t.Errorf("mem %d MB: got %d KB, want %d", c.mem, got, c.want)
		}
	}
	lv := xrayPolicy()["levels"].(map[string]any)["0"].(map[string]any)
	if _, ok := lv["bufferSize"]; !ok {
		t.Fatal("bufferSize missing from the Xray policy")
	}
}
