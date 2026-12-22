//go:build darwin

package app

import (
	"os"
	"os/exec"
	"sync"
)

// macOS 钥匙串 ACL 按代码签名信任访问应用；ad-hoc 签名每次重建/升级都换 cdhash，授权无法沿用。
func shouldUseFileSecrets() bool {
	darwinSecretStoreOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil || !appBundleExecutable(exe) {
			return
		}
		out, _ := exec.Command("/usr/bin/codesign", "-d", "--verbose=2", exe).CombinedOutput()
		darwinFileSecrets = !stableCodeSignature(string(out))
	})
	return darwinFileSecrets
}

var (
	darwinSecretStoreOnce sync.Once
	darwinFileSecrets     bool
)
