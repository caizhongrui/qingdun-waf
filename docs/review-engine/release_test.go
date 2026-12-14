package review

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"

	lts "github.com/corazawaf/coraza-coreruleset/lts/v4"
)

// Only for offline review. Never interpret rules from an arbitrary file.
var reviewZIP = flag.String("review-crs-zip", "", "local official CRS minimal ZIP for the compatibility suite")

type reviewBundle struct {
	root                  fs.FS
	setup, rules, version string
}

// CRS 4.31 changed the representation of both policy lists. Keep policy
// values independent of the format used by a particular reviewed release.
func (b reviewBundle) list(tokens ...string) string {
	if b.version == "4.31.0" {
		return "|" + strings.Join(tokens, "| |") + "|"
	}
	return strings.Join(tokens, " ")
}

func reviewRules(t *testing.T) reviewBundle {
	t.Helper()
	if *reviewZIP == "" {
		return reviewBundle{lts.FS, "Include @crs-setup-lts.conf.example", "Include @owasp_crs_lts/*.conf", "4.25.2"}
	}
	f, err := os.Open(*reviewZIP)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const maxZIP = 2 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxZIP+1))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > maxZIP {
		t.Fatal("review package too large")
	}
	// SHA-256 values of the corresponding -minimal.zip assets on the upstream releases.
	version := map[string]string{
		"bc804591ce5b6c8326235fe763ac09abefb99d5565e42f7a89c17e88ee582535": "4.25.2",
		"27ae3ce7a785472c42426270798ff1415cfd5dd5b8d4cea7fc2bebeed9334418": "4.30.0",
		"50c26eb612ddd914eb208799f2fc347a4129e833ad2424c520a6b76e8a91c9bf": "4.31.0",
	}[fmt.Sprintf("%x", sha256.Sum256(data))]
	if version == "" {
		t.Fatal("unrecognized CRS minimal ZIP digest")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	root, err := fs.Sub(archive, "coreruleset-"+version)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("reviewing CRS %s (minimal ZIP)", version)
	return reviewBundle{root, "Include crs-setup.conf.example", "Include rules/*.conf", version}
}
