package core

import (
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"strings"
)

func newRecoveryTarget(path string, isFile bool) recoveryTarget {
	return recoveryTarget{Path: path, SearchName: filepath.Base(path), IsFile: isFile, DiskFiles: map[string]int64{}, DiskFilePaths: map[string]string{}}
}

func recoveryFileInfo(entry os.DirEntry, path string) (os.FileInfo, error) {
	info, err := entry.Info()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("recovery path contains non-regular file: %s", path)
	}
	return info, nil
}

// addDiskFile 让扫描与执行使用相同的相对路径校验，拒绝规范化后重名的文件。
func (target *recoveryTarget) addDiskFile(path string, size int64) error {
	relative := filepath.Base(path)
	if !target.IsFile {
		var err error
		relative, err = filepath.Rel(target.Path, path)
		if err != nil {
			return err
		}
	}
	relative = filepath.ToSlash(relative)
	normalized, ok := normalizeRecoveryRelativePath(relative)
	if !ok {
		return fmt.Errorf("invalid recovery relative path: %s", relative)
	}
	if _, exists := target.DiskFiles[normalized]; exists {
		return fmt.Errorf("duplicate recovery relative path: %s", relative)
	}
	target.DiskFiles[normalized] = size
	target.DiskFilePaths[normalized] = relative
	return nil
}

func scanRecoveryPath(value string) (recoveryTarget, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return recoveryTarget{}, fmt.Errorf("recovery path is required")
	}
	target, err := filepath.Abs(value)
	if err != nil {
		return recoveryTarget{}, err
	}
	target = filepath.Clean(target)
	info, err := os.Stat(target)
	if err != nil {
		return recoveryTarget{}, fmt.Errorf("inspect recovery path: %w", err)
	}
	result := newRecoveryTarget(target, info.Mode().IsRegular())
	if result.IsFile {
		err = result.addDiskFile(target, info.Size())
		return result, err
	}
	if !info.IsDir() {
		return recoveryTarget{}, fmt.Errorf("recovery path must be a regular file or directory")
	}
	err = filepath.WalkDir(target, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := recoveryFileInfo(entry, path)
		if err != nil {
			return err
		}
		return result.addDiskFile(path, info.Size())
	})
	if err != nil {
		return recoveryTarget{}, err
	}
	return result, nil
}

func normalizeRecoveryRelativePath(value string) (string, bool) {
	value = strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")
	if value == "" || strings.HasPrefix(value, "/") {
		return "", false
	}
	cleaned := pathpkg.Clean(value)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	for _, part := range strings.Split(cleaned, "/") {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
	}
	if runtime.GOOS == "windows" {
		cleaned = strings.ToLower(cleaned)
	}
	return cleaned, true
}

func recoveryNameEqual(left, right string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}
