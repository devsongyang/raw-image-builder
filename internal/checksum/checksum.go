package checksum

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

var (
	bsdSHA256 = regexp.MustCompile(`(?i)^SHA256\s*\((.+)\)\s*=\s*([0-9a-f]{64})\s*$`)
	plainHex  = regexp.MustCompile(`(?i)^([0-9a-f]{64})(?:\s+\*?(.+))?$`)
)

func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func LookupExpected(sumsContent, fileName string) (string, error) {
	base := fileName
	if i := strings.LastIndex(fileName, "/"); i >= 0 {
		base = fileName[i+1:]
	}
	scanner := bufio.NewScanner(strings.NewReader(sumsContent))
	var fallback string
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := bsdSHA256.FindStringSubmatch(line); m != nil {
			name := strings.TrimSpace(m[1])
			if name == base || strings.HasSuffix(name, "/"+base) {
				return strings.ToLower(m[2]), nil
			}
			continue
		}
		if m := plainHex.FindStringSubmatch(line); m != nil {
			hash := strings.ToLower(m[1])
			name := strings.TrimSpace(m[2])
			if name == "" {
				fallback = hash
				continue
			}
			name = strings.TrimPrefix(name, "*")
			if name == base || strings.HasSuffix(name, "/"+base) {
				return hash, nil
			}
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("no SHA256 entry for %s", base)
}

func VerifyFile(path, sumsContent, fileName string) (string, error) {
	expected, err := LookupExpected(sumsContent, fileName)
	if err != nil {
		return "", err
	}
	actual, err := FileSHA256(path)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(actual, expected) {
		return actual, fmt.Errorf("SHA256 mismatch for %s: got %s want %s", fileName, actual, expected)
	}
	return actual, nil
}
