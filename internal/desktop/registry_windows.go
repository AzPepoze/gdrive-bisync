//go:build windows

package desktop

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

func createKey(path string) (registry.Key, error) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE|registry.QUERY_VALUE)
	return key, err
}

func setStringValue(path, name, data string) error {
	key, err := createKey(path)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(name, data)
}

func readStringValue(path, name string) (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	return value, err
}

func valueExists(path, name string) (bool, error) {
	_, err := readStringValue(path, name)
	if isMissing(err) {
		return false, nil
	}
	return err == nil, err
}

func deleteValue(path, name string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if isMissing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	return ignoreMissing(key.DeleteValue(name))
}

func deleteKey(path string) error {
	return ignoreMissing(registry.DeleteKey(registry.CURRENT_USER, path))
}

func isMissing(err error) bool {
	return errors.Is(err, registry.ErrNotExist)
}

func ignoreMissing(err error) error {
	if isMissing(err) {
		return nil
	}
	return err
}
