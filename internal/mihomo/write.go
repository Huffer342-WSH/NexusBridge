package mihomo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ReadFile 只接受普通文件，nil 表示文件尚不存在。
func ReadFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("无法读取 Mihomo 普通配置文件")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("读取 Mihomo 文件失败")
	}
	return data, nil
}

// Backup 为本次替换保存只读用途的私有原始副本。
func Backup(path string, data []byte) (string, error) {
	if data == nil {
		return "", nil
	}
	return writePrivateFile(filepath.Dir(path), ".nexusbridge-*.bak", data)
}

// CheckFile 确认文件仍等于预览或本次写入的版本。
func CheckFile(path, expected string) error {
	data, err := ReadFile(path)
	if err != nil {
		return err
	}
	if Digest(data) != expected {
		return errors.New("配置已经发生变化，请重新预览")
	}
	return nil
}

// Replace 在同一目录校验、复核并原子替换文件。仅回滚初始化时允许恢复到不存在的状态。
// binary 由本机后端指定，留空时尝试 PATH 中的 Mihomo，绝不接受来自模板的命令。
func Replace(ctx context.Context, path, expected string, data []byte, binary string) error {
	if err := CheckFile(path, expected); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if data == nil {
		if expected == "" {
			return nil
		}
		return os.Remove(path)
	}
	if _, err := parseConfig(data); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := writePrivateFile(dir, ".nexusbridge-*.yaml", data)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if binary == "" {
		if found, e := exec.LookPath("mihomo"); e == nil {
			binary = found
		}
	}
	if binary != "" {
		check, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if exec.CommandContext(check, binary, "-t", "-d", dir, "-f", tmp).Run() != nil {
			return errors.New("mihomo -t 校验失败，已保留原配置")
		}
	}
	if err = CheckFile(tmp, Digest(data)); err != nil {
		return err
	}
	if expected != "" {
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() {
			return errors.New("配置文件已变化")
		}
		if err = os.Chmod(tmp, info.Mode().Perm()&0664); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = CheckFile(path, expected); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// writePrivateFile 以仅当前用户可读写的权限创建含有订阅密钥的临时文件或备份。
func writePrivateFile(dir, pattern string, data []byte) (string, error) {
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}
