package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
)

func runClean(inputDir, outputFile string, r2Client *R2Client) {
	// Regular expression to match DASHSCOPE_API_KEY=sk-...
	// Go does not support negative lookahead, so we match DASHSCOPE_API_KEY=(sk-[a-fA-F0-9]+)
	// and check if length of the key equals exactly 35 (sk- + 32 hex chars).
	pattern := regexp.MustCompile(`DASHSCOPE_API_KEY=(sk-[a-fA-F0-9]+)`)

	foundKeys := make(map[string]struct{})

	info, err := os.Stat(inputDir)
	if err != nil || !info.IsDir() {
		fmt.Printf("Error: Directory '%s' not found.\n", inputDir)
		os.Exit(1)
	}

	fmt.Printf("Scanning directory: %s\n", inputDir)

	absOutputFile, _ := filepath.Abs(outputFile)

	err = filepath.Walk(inputDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // ignore individual error and keep walking
		}
		if info.IsDir() {
			return nil
		}

		absPath, _ := filepath.Abs(path)
		if absPath == absOutputFile {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			fmt.Printf("  [!] Error opening %s: %v\n", info.Name(), err)
			return nil
		}
		defer f.Close()

		contentBytes, err := io.ReadAll(f)
		if err != nil {
			fmt.Printf("  [!] Error reading %s: %v\n", info.Name(), err)
			return nil
		}

		content := string(contentBytes)
		matches := pattern.FindAllStringSubmatch(content, -1)
		
		count := 0
		for _, m := range matches {
			if len(m) > 1 {
				key := m[1]
				// Check if the hex key (excluding "sk-") is exactly 32 chars
				if len(key) == 35 { // len("sk-") = 3 + 32 = 35
					foundKeys[key] = struct{}{}
					count++
				}
			}
		}

		if count > 0 {
			fmt.Printf("  Found %d matches in %s\n", count, info.Name())
		}

		return nil
	})

	if err != nil {
		fmt.Printf("Error walking directory: %v\n", err)
	}

	fmt.Printf("\nTotal unique keys found: %d\n", len(foundKeys))

	if len(foundKeys) > 0 {
		var sortedKeys []string
		for k := range foundKeys {
			sortedKeys = append(sortedKeys, k)
		}
		sort.Strings(sortedKeys)

		f, err := os.Create(outputFile)
		if err != nil {
			fmt.Printf("Error writing output file: %v\n", err)
			return
		}

		for _, k := range sortedKeys {
			_, _ = f.WriteString(k + "\n")
		}
		_ = f.Close()
		fmt.Printf("Successfully wrote keys to: %s\n", outputFile)

	} else {
		fmt.Println("No matching keys found.")
	}
}
