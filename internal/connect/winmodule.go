package connect

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Only the Windows target embeds the reviewed DLLs. Use hashes of both
// binaries, since even a matching version and architecture are insufficient.
var windowsAssets fs.FS

func bundledDLL(binary string) (string, string, error) {
	if windowsAssets == nil {
		return "", "", nil
	}
	f, err := os.Open(binary)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, (128<<20)+1))
	if err != nil || n > 128<<20 {
		return "", "", errors.New("无法核对 nginx.exe 文件。")
	}
	key := fmt.Sprintf("win_njs/%x.", h.Sum(nil))
	files, err := fs.Glob(windowsAssets, key+"*.dll")
	if err != nil || len(files) > 1 {
		return "", "", errors.New("轻盾内置的 Windows 模块清单异常。")
	}
	if len(files) == 0 {
		return "", "", nil
	}
	digest := strings.TrimSuffix(strings.TrimPrefix(files[0], key), ".dll")
	if raw, err := hex.DecodeString(digest); err != nil || len(raw) != sha256.Size {
		return "", "", errors.New("内置模块的校验信息不完整。")
	}
	return files[0], digest, nil
}

// Win32 nginx.org distributions do not include njs. A host administrator
// may pin a compatible vendor DLL once, independently of the HTTP console.
func windowsPackage(binary, version string) (modulePackage, error) {
	const hint = "未找到适配当前 nginx.exe 的可信 njs。可使用已含兼容模块的版本，原配置未改动。"
	asset, pin, err := bundledDLL(binary)
	if err != nil {
		return modulePackage{}, err
	}
	sum := strings.ToLower(os.Getenv("QD_NJS_WINDOWS_SHA256"))
	if asset != "" {
		sum = pin
	}
	exe, err := pe.Open(binary)
	if err != nil {
		return modulePackage{}, errors.New("无法确认 nginx.exe 的架构。")
	}
	defer exe.Close()
	// A standard Nginx dynamic module imports Nginx core functions from
	// the host executable. A vendor pin cannot supply missing host exports.
	var export *pe.DataDirectory
	switch header := exe.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		export = &header.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
	case *pe.OptionalHeader64:
		export = &header.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
	}
	if export == nil || export.VirtualAddress == 0 || export.Size == 0 {
		return modulePackage{}, errors.New("此 nginx.exe 未导出 njs 所需的接口，无法单独加装 DLL。原配置未改动。可接入 Docker Desktop 中的 Nginx 容器。")
	}
	digest, err := hex.DecodeString(sum)
	if err != nil || len(digest) != sha256.Size {
		return modulePackage{}, errors.New(hint)
	}
	arch, ok := winArch(exe.Machine)
	if !ok {
		return modulePackage{}, errors.New("无法识别 nginx.exe 的架构。")
	}
	pkg := modulePackage{System: "windows", Version: version, SHA256: sum, Arch: arch}
	if asset != "" {
		pkg.Embedded = asset
		return pkg, nil
	}
	if dir := os.Getenv("QD_NJS_CACHE"); dir != "" {
		if !filepath.IsAbs(dir) {
			return modulePackage{}, errors.New("请为 Windows njs 缓存指定绝对路径。")
		}
		file := filepath.Join(dir, pkg.name())
		info, e := os.Lstat(file)
		if e == nil && info.Mode().IsRegular() {
			pkg.Cache = file
			return pkg, nil
		}
		if !os.IsNotExist(e) {
			return modulePackage{}, errors.New("无法读取 Windows njs 缓存文件。")
		}
	}
	source, err := url.Parse(os.Getenv("QD_NJS_WINDOWS_URL"))
	if err != nil || source.Scheme != "https" || source.Hostname() == "" || source.User != nil || source.Fragment != "" {
		return modulePackage{}, errors.New(hint)
	}
	pkg.Source = source.String()
	return pkg, nil
}
func winArch(machine uint16) (string, bool) {
	arch, ok := map[uint16]string{pe.IMAGE_FILE_MACHINE_I386: "386", pe.IMAGE_FILE_MACHINE_AMD64: "amd64", pe.IMAGE_FILE_MACHINE_ARM64: "arm64"}[machine]
	return arch, ok
}
func (pkg modulePackage) checkDLL(data []byte) error {
	dll, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		return errors.New("Windows 模块不是有效的 DLL。")
	}
	defer dll.Close()
	arch, ok := winArch(dll.Machine)
	if !ok || arch != pkg.Arch || dll.Characteristics&pe.IMAGE_FILE_DLL == 0 {
		return errors.New("Windows 模块的文件类型或架构与 nginx.exe 不匹配，原配置未改动。")
	}
	return nil
}
