package mihomo

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// writeDocument 在同目录写入并验证配置。更新分流模板前备份原始字节，最后一步才替换文件。
func writeDocument(path string, root *yaml.Node, original []byte, backup bool) (string, error) {
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(root); err != nil {
		return "", errors.New("无法生成 Mihomo 配置")
	}
	if err := encoder.Close(); err != nil {
		return "", err
	}
	if _, err := parseConfig(output.Bytes()); err != nil {
		return "", fmt.Errorf("新配置未通过 YAML 检查，已保留原文件：%w", err)
	}
	dir := filepath.Dir(path)
	temp, err := writePrivateFile(dir, ".config.yaml.*", output.Bytes())
	if err != nil {
		return "", err
	}
	defer os.Remove(temp)
	// 下载模板期间用户可能已从其他应用修改配置，不能覆盖更新后的文件。
	info, err := os.Lstat(path)
	if original == nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", errors.New("配置路径发生变化，请重新载入")
		}
	} else {
		if err != nil || !info.Mode().IsRegular() {
			return "", errors.New("配置文件已变化或不是普通文件，请重新载入")
		}
		current, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(original, current) {
			return "", errors.New("配置已被其他程序修改，请重新载入后再试")
		}
	}
	var backupPath string
	if backup && original != nil {
		backupPath, err = writePrivateFile(dir, "config.yaml.*.bak", original)
		if err != nil {
			return "", fmt.Errorf("备份失败，已保留原文件：%w", err)
		}
	}
	if err := os.Rename(temp, path); err != nil {
		if backupPath != "" {
			_ = os.Remove(backupPath)
		}
		return "", fmt.Errorf("保存 Mihomo 配置失败：%w", err)
	}
	return backupPath, nil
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
