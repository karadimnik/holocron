package discover

import (
	"net/netip"
	"strings"
	"testing"

	"holocron/internal/config"
)

func dev(ip string, rtsp bool, mac string) found {
	return found{IP: netip.MustParseAddr(ip), Port: 554, RTSP: rtsp, MAC: mac, Answer: map[bool]string{true: "RTSP/1.0 200 OK", false: "TCP open, but it does not speak RTSP"}[rtsp]}
}

func mac(n string) string { return "aa:bb:cc:dd:ee:" + n }

// The comparison matrix, pure: known, new, moved (one exact MAC match), ambiguous (two devices with
// the MAC; the one device at another camera's address; two cameras claiming one device), missing
// (with and without a stored MAC), unchecked (a hostname, outside the scan), open (not RTSP).
func TestCompareDiscovered(t *testing.T) {
	cams := []config.Camera{
		{Name: "Front Door", IP: "192.168.1.50", MAC: mac("01")},
		{Name: "Garage", IP: "192.168.1.51", MAC: mac("02")},
		{Name: "Yard", IP: "192.168.1.52", MAC: mac("03")},
		{Name: "Shed", IP: "192.168.1.53", MAC: mac("04")},
		{Name: "Pool", IP: "192.168.1.54"},
		{Name: "Gate", IP: "cam.example.com"},
		{Name: "Far", IP: "10.0.0.5", MAC: mac("09")},
		{Name: "Side", IP: "192.168.1.55", MAC: mac("05")},
		{Name: "Porch", IP: "192.168.1.57:8554", MAC: mac("06")},
		{Name: "Hall", IP: "192.168.1.58"},
		{Name: "Dup1", IP: "192.168.1.60", MAC: mac("07")},
		{Name: "Dup2", IP: "192.168.1.61", MAC: mac("07")},
	}
	devs := []found{
		dev("192.168.1.15", true, "bb:bb:cc:dd:ee:0f"), dev("192.168.1.20", false, "bb:bb:cc:dd:ee:14"),
		dev("192.168.1.50", true, mac("01")), dev("192.168.1.57", true, mac("05")), dev("192.168.1.58", true, mac("08")),
		dev("192.168.1.77", true, mac("02")), dev("192.168.1.80", true, mac("03")), dev("192.168.1.81", true, mac("03")),
		dev("192.168.1.90", true, mac("07")), dev("192.168.1.91", true, ""), dev("192.168.1.30", true, mac("09")),
	}
	devs[9].Port = 8554
	inScan := func(a netip.Addr) bool { return netip.MustParsePrefix("192.168.1.0/24").Contains(a) }
	rows, drows := Compare(cams, devs, inScan)
	want := map[string]string{"Front Door": "known", "Garage": "moved", "Yard": "ambiguous", "Shed": "missing", "Pool": "missing", "Gate": "unchecked",
		"Far": "unchecked", "Side": "ambiguous", "Porch": "known", "Hall": "known", "Dup1": "ambiguous", "Dup2": "ambiguous"}
	for _, r := range rows {
		if r.State != want[r.Name] {
			t.Errorf("%s: %s, want %s (%s)", r.Name, r.State, want[r.Name], r.Note)
		}
		if (r.Command != "") != (r.State == "moved") {
			t.Errorf("%s: command %q in state %s", r.Name, r.Command, r.State)
		}
	}
	byName := map[string]Camera{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	if g := byName["Garage"]; g.Found != "192.168.1.77" || g.Command != `holocron cam set "Garage" --ip 192.168.1.77` {
		t.Errorf("moved: %+v", g)
	}
	if y := byName["Yard"]; len(y.Candidates) != 2 || !strings.Contains(y.Note, "2 devices") {
		t.Errorf("two devices with one MAC: %+v", y)
	}
	if !strings.Contains(byName["Pool"].Note, "--save-macs") || strings.Contains(byName["Shed"].Note, "--save-macs") {
		t.Errorf("missing hints: %q / %q", byName["Pool"].Note, byName["Shed"].Note)
	}
	if !strings.Contains(byName["Side"].Note, `"Porch"`) || !strings.Contains(byName["Porch"].Note, "another device") {
		t.Errorf("a MAC at another camera's address: %q / %q", byName["Side"].Note, byName["Porch"].Note)
	}
	if !strings.Contains(byName["Dup1"].Note, "2 cameras") {
		t.Errorf("two cameras, one device: %q", byName["Dup1"].Note)
	}
	wantDev := map[string]string{"192.168.1.15": "new", "192.168.1.20": "open", "192.168.1.50": "known", "192.168.1.57": "known", "192.168.1.58": "known",
		"192.168.1.77": "moved", "192.168.1.80": "ambiguous", "192.168.1.81": "ambiguous", "192.168.1.90": "ambiguous", "192.168.1.91": "new", "192.168.1.30": "new"}
	for _, d := range drows {
		if d.State != wantDev[d.IP] {
			t.Errorf("device %s: %s, want %s", d.IP, d.State, wantDev[d.IP])
		}
		switch d.IP {
		case "192.168.1.15":
			if d.Command != `holocron cam add --name "Camera 15" --ip 192.168.1.15 --quality stream1 --mac bb:bb:cc:dd:ee:0f` {
				t.Errorf("new: %q", d.Command)
			}
		case "192.168.1.91":
			if d.Command != `holocron cam add --name "Camera 91" --ip 192.168.1.91:8554 --quality stream1` {
				t.Errorf("new without a MAC, on 8554: %q", d.Command)
			}
		case "192.168.1.77":
			if d.Camera != "Garage" {
				t.Errorf("moved device: %+v", d)
			}
		}
	}
	ch := Changes(cams, rows, devs)
	if len(ch) != 2 || ch[0] != (Change{Camera: "Garage", Field: "IP", From: "192.168.1.51", To: "192.168.1.77"}) ||
		ch[1] != (Change{Camera: "Hall", Field: "MAC", To: mac("08")}) {
		t.Errorf("changes: %+v", ch)
	}
	if n := suggestName(netip.MustParseAddr("192.168.2.15"), map[string]bool{"camera 15": true}); n != "Camera 2-15" {
		t.Error(n)
	}
}
