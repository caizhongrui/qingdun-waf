package telemetry

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/netip"
	"os"
	"runtime"
	"strings"

	"qingdun/internal/domain"
)

// The nullable edge_ref in events v3 holds a versioned, sealed ingress address.
// Older binaries ignore it, and older records have only a client_tag.
const sourcePrefix = "ip1:"
const sourceKeyFile = "event-ip.key"

func sourceCipher(dir string) (cipher.AEAD, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(sourceKeyFile)
	var key []byte
	switch {
	case errors.Is(err, os.ErrNotExist):
		key = make([]byte, 32)
		rand.Read(key)
		// The service holds the data directory lock. Never replace a key.
		f, err := root.OpenFile(sourceKeyFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		_, err = f.Write(key)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if !info.Mode().IsRegular() || info.Size() != 32 || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
			return nil, errors.New("事件密钥文件格式或权限不正确")
		}
		key, err = root.ReadFile(sourceKeyFile)
		if err != nil {
			return nil, err
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Seal only retained events on the background writer, never normal traffic.
// Bind the address to this site and request to prevent row substitution.
func (a *Recorder) sealSource(e domain.Event) string {
	if a.sourceKey == nil || e.SourceIP == "" || e.Site == "" {
		return ""
	}
	ip, err := netip.ParseAddr(e.SourceIP)
	if err != nil || ip.Zone() != "" {
		return ""
	}
	data := a.sourceKey.Seal(nil, nil, ip.Unmap().AsSlice(), []byte(e.Site+"/"+e.ID))
	return sourcePrefix + base64.RawStdEncoding.EncodeToString(data)
}

func (a *Recorder) openSource(e domain.Event, ref string) string {
	encoded, ok := strings.CutPrefix(ref, sourcePrefix)
	if !ok || a.sourceKey == nil {
		return ""
	}
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}
	raw, err := a.sourceKey.Open(nil, nil, data, []byte(e.Site+"/"+e.ID))
	if err != nil {
		return ""
	}
	ip, ok := netip.AddrFromSlice(raw)
	if !ok {
		return ""
	}
	return ip.Unmap().String()
}
