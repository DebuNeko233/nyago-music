/*
验证磁盘缓存清理是否保留用户文件。
*/

package disk

import (
	"os"
	"path/filepath"
	"testing"
)

// 未命中缓存命名规范的文件不应被清理或淘汰。
func TestRegressionDiskUnknown(t *testing.T) {
	for _, mode := range []string{"clear", "prune"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			s := New(dir, 128)
			defer s.Close()
			path := filepath.Join(dir, "notes.txt")
			if err := os.WriteFile(path, make([]byte, 512), 0600); err != nil {
				t.Fatal(err)
			}
			if s.Size() != 0 {
				t.Fatal("unmanaged files consumed quota")
			}
			if mode == "clear" {
				done := make(chan struct{})
				s.Clear("", func() { close(done) })
				<-done
			} else {
				s.Put("a", "b", []byte("ok"), s.Epoch())
			}
			if _, err := os.Stat(path); os.IsNotExist(err) {
				t.Error("unrelated notes removed")
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Even a valid-looking key must not make a link or directory disposable.
func TestIndexedCachePreservesLinksAndDirectories(t *testing.T) {
	dir := t.TempDir()
	s := NewIndexed(dir, 1<<20, "metadata")
	defer s.Close()
	folder, link := filepath.Join(dir, name("a", "folder")), filepath.Join(dir, name("a", "link"))
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "personal.entry")
	if err := os.WriteFile(target, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("links unavailable: %v", err)
	}
	s.Put("a", "audio", []byte("content"), s.Epoch())
	done := make(chan struct{})
	s.Clear("", func() { close(done) })
	<-done
	for _, path := range []string{folder, link, target} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatal(err)
		}
	}
	if s.Size() != 0 {
		t.Fatal("unrelated files consumed quota")
	}
}
