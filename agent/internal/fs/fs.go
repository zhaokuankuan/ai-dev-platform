package fs

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"is_dir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

func resolvePath(p string) (string, error) {
	if p == "" || p == "." {
		return os.Getwd()
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func List(dir string) (map[string]any, error) {
	abs, err := resolvePath(dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Entry{
			Name:    e.Name(),
			Path:    filepath.Join(abs, e.Name()),
			IsDir:   e.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Name < out[j].Name
	})
	return map[string]any{
		"path":   abs,
		"parent": filepath.Dir(abs),
		"items":  out,
	}, nil
}

func Read(path string) (map[string]any, error) {
	abs, err := resolvePath(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("出于安全策略拒绝读取符号链接")
	}
	if info.IsDir() {
		return nil, errors.New("目标为目录而非文件")
	}
	if info.Size() > 2*1024*1024 {
		return nil, errors.New("文件大于 2MB，请使用终端分段查看")
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"path":    abs,
		"size":    info.Size(),
		"content": string(b),
	}, nil
}

func Write(path, content string) (map[string]any, error) {
	abs, err := resolvePath(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		return nil, err
	}
	return map[string]any{"path": abs, "written_bytes": len(content)}, nil
}

func Mkdir(path string) (map[string]any, error) {
	abs, err := resolvePath(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return map[string]any{"path": abs, "created": true}, nil
}
