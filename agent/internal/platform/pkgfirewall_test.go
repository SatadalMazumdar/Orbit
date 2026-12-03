// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/model"
)

func TestPackageRules(t *testing.T) {
	const exe = `C:\Program Files\WindowsApps\Orbit_4.7.0.0_x64__abc\Orbit.exe`
	rule := func(s string) string { return "v2.33|Active=TRUE|Dir=In|App=" + exe + "|Name=Orbit|" + s + "|" }
	for name, c := range map[string]struct {
		rules []string
		want  string
	}{
		"declared":        {[]string{rule("Action=Allow|Protocol=6|LPort=17800|Profile=Private")}, "ok"},
		"range":           {[]string{rule("Action=Allow|Protocol=6|LPort=17790-17810|Profile=Private")}, "ok"},
		"all profiles":    {[]string{rule("Action=Allow|Protocol=6")}, "ok"},
		"private+domain":  {[]string{rule("Action=Allow|Protocol=6|LPort=17800|Profile=Domain|Profile=Private")}, "ok"},
		"public only":     {[]string{rule("Action=Allow|Protocol=6|LPort=17800|Profile=Public")}, "missing"},
		"other port":      {[]string{rule("Action=Allow|Protocol=6|LPort=17801|Profile=Private")}, "missing"},
		"udp":             {[]string{rule("Action=Allow|Protocol=17|LPort=17800|Profile=Private")}, "missing"},
		"inactive":        {[]string{strings.Replace(rule("Action=Allow|Protocol=6|LPort=17800"), "Active=TRUE", "Active=FALSE", 1)}, "missing"},
		"other exe":       {[]string{strings.Replace(rule("Action=Allow|Protocol=6|LPort=17800"), exe, `C:\Other.exe`, 1)}, "missing"},
		"declined prompt": {[]string{rule("Action=Allow|Protocol=6|LPort=17800"), rule("Action=Block|Protocol=6|Profile=Private")}, "blocked"},
		"block on public": {[]string{rule("Action=Allow|Protocol=6|LPort=17800"), rule("Action=Block|Protocol=6|Profile=Public")}, "ok"},
		"none":            {nil, "missing"},
	} {
		if got := packageRulesState(c.rules, exe, 17800, "6"); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	if packageRulesState([]string{rule("Action=Allow|Protocol=6|LPort=17800")}, "", 17800, "6") != "missing" {
		t.Error("empty exe matched")
	}
}

// TestPackageManifestPorts: the ports the Store package's firewall rules open are Orbit's defaults.
func TestPackageManifestPorts(t *testing.T) {
	if PackagePort != model.DefaultPort {
		t.Fatalf("PackagePort %d, model.DefaultPort %d", PackagePort, model.DefaultPort)
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "packaging", "windows", "msix", "AppxManifest.xml.in"))
	if err != nil {
		t.Skip("no packaging/windows/msix in this tree:", err)
	}
	m := string(b)
	for _, want := range []string{
		`IPProtocol="TCP" LocalPortMin="17800" LocalPortMax="17800" Profile="private"`,
		`IPProtocol="TCP" LocalPortMin="17801" LocalPortMax="17801" Profile="domainAndPrivate"`,
		`IPProtocol="UDP" LocalPortMin="17801" LocalPortMax="17801" Profile="domainAndPrivate"`,
	} {
		if !strings.Contains(m, want) {
			t.Errorf("manifest lacks %s", want)
		}
	}
}
