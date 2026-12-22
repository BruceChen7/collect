package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
)

type secretStore interface {
	Get(account string) (string, bool, error)
	Set(account, value string) error
	Delete(account string) error
}

type scopeSecrets struct{ s core.Secrets }

func (s scopeSecrets) Get(account string) (string, bool, error) { return s.s.Get(account) }
func (s scopeSecrets) Set(account, value string) error          { return s.s.Set(account, value) }
func (s scopeSecrets) Delete(account string) error              { return s.s.Delete(account) }

type secretsFile struct {
	Items   map[string]string `json:"items,omitempty"`
	Checked []string          `json:"checked,omitempty"`
}

type fileSecrets struct {
	path    string
	inner   secretStore
	mu      sync.Mutex
	items   map[string]string
	checked map[string]bool
	loaded  bool
}

func newFileSecrets(path string, inner secretStore) *fileSecrets {
	return &fileSecrets{path: path, inner: inner}
}

func chooseSecretStore(cx *core.Scope) secretStore {
	base := scopeSecrets{cx.Secrets()}
	if cx.DataDir() == "" || !shouldUseFileSecrets() {
		return base
	}
	return newFileSecrets(filepath.Join(cx.DataDir(), "secrets.json"), base)
}

func (f *fileSecrets) loadLocked() error {
	if f.loaded {
		return nil
	}
	items := map[string]string{}
	checked := map[string]bool{}
	data, err := os.ReadFile(f.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		var sf secretsFile
		if err := json.Unmarshal(data, &sf); err != nil {
			return err
		}
		for k, v := range sf.Items {
			items[k] = v
		}
		for _, k := range sf.Checked {
			checked[k] = true
		}
	}
	f.items, f.checked, f.loaded = items, checked, true
	return nil
}

func (f *fileSecrets) persistLocked(items map[string]string, checked map[string]bool) error {
	sf := secretsFile{Items: items, Checked: make([]string, 0, len(checked))}
	for k := range checked {
		sf.Checked = append(sf.Checked, k)
	}
	sort.Strings(sf.Checked)
	data, err := json.Marshal(sf)
	if err != nil {
		return err
	}
	return writeFileAtomic0600(f.path, data)
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (f *fileSecrets) Get(account string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.loadLocked(); err != nil {
		return "", false, err
	}
	if v, ok := f.items[account]; ok {
		return v, true, nil
	}
	if f.checked[account] || f.inner == nil {
		return "", false, nil
	}
	value, ok, err := f.inner.Get(account)
	if err != nil {
		return "", false, err
	}
	items := cloneStringMap(f.items)
	checked := cloneBoolMap(f.checked)
	checked[account] = true
	if ok {
		items[account] = value
	}
	if err := f.persistLocked(items, checked); err != nil {
		return "", false, err
	}
	f.items, f.checked = items, checked
	return value, ok, nil
}

func (f *fileSecrets) Set(account, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.loadLocked(); err != nil {
		return err
	}
	items := cloneStringMap(f.items)
	checked := cloneBoolMap(f.checked)
	items[account] = value
	checked[account] = true
	if err := f.persistLocked(items, checked); err != nil {
		return err
	}
	f.items, f.checked = items, checked
	return nil
}

func (f *fileSecrets) Delete(account string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.loadLocked(); err != nil {
		return err
	}
	items := cloneStringMap(f.items)
	checked := cloneBoolMap(f.checked)
	delete(items, account)
	checked[account] = true
	if err := f.persistLocked(items, checked); err != nil {
		return err
	}
	f.items, f.checked = items, checked
	return nil
}

func writeFileAtomic0600(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Chmod(0o600); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func appBundleExecutable(exe string) bool {
	return strings.HasSuffix(filepath.ToSlash(filepath.Dir(exe)), ".app/Contents/MacOS")
}

func stableCodeSignature(out string) bool {
	authority, team := false, false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Signature=adhoc"), strings.Contains(line, "not signed at all"):
			return false
		case strings.HasPrefix(line, "Authority="):
			authority = true
		case strings.HasPrefix(line, "TeamIdentifier="):
			v := strings.TrimSpace(strings.TrimPrefix(line, "TeamIdentifier="))
			team = v != "" && v != "not set"
		}
	}
	return authority && team
}
