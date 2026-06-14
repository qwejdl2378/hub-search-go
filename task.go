package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
	"strings"
)

func runTask(query string, cwd string, limit int, threads int, r2Client *R2Client, verbose bool) {
	baseDir := cwd
	if baseDir == "" {
		var err error
		baseDir, err = os.Getwd()
		if err != nil {
			fmt.Printf("[!] Error getting current working directory: %v\n", err)
			os.Exit(1)
		}
	}

	hubDir := filepath.Join(baseDir, ".hub-search")
	currentDir := filepath.Join(hubDir, ".current")

	startTime := time.Now()
	startStr := startTime.Format("2006-01-02 15:04:05")

	if err := os.MkdirAll(hubDir, 0755); err != nil {
		fmt.Printf("[!] Error creating .hub-search directory: %v\n", err)
		os.Exit(1)
	}

	if _, err := os.Stat(currentDir); err == nil {
		if err := os.RemoveAll(currentDir); err != nil {
			fmt.Printf("[!] Error cleaning up existing .current directory: %v\n", err)
			os.Exit(1)
		}
	}

	if err := os.MkdirAll(currentDir, 0755); err != nil {
		fmt.Printf("[!] Error creating .current directory: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("[%s] Starting Task...\n", startStr)
	fmt.Printf("Working directory: %s\n", baseDir)
	fmt.Printf("Task output dir: %s\n", currentDir)
	fmt.Println(strings.Repeat("=", 50))

	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("\n[!] Task Panicked: %v\n", r)
			os.Exit(1)
		}
	}()

	// Step 1: Search
	// We pass r2Client as nil here so that we don't upload the intermediate files to R2 in the currentDir (.current).
	// We will upload all files from the finalized timestamp directory at the end.
	fmt.Println("\n>>> Step 1: Searching GitHub...")
	runSearch(query, limit, "", true, currentDir, nil)

	// Step 2: Clean
	fmt.Println("\n>>> Step 2: Cleaning results...")
	cleanKeysFile := filepath.Join(currentDir, "clean_keys.txt")
	runClean(currentDir, cleanKeysFile, nil)

	// Step 3: Verify
	fmt.Println("\n>>> Step 3: Verifying keys...")
	// Check if clean_keys.txt exists and has content
	info, err := os.Stat(cleanKeysFile)
	if err == nil && info.Size() > 0 {
		runVerify(cleanKeysFile, currentDir, threads, "", r2Client, verbose)
	} else {
		fmt.Println("Skipping verification: No keys found in cleaning step.")
	}

	// Finalize
	endTime := time.Now()
	duration := endTime.Sub(startTime).Seconds()

	fmt.Println("\n>>> Finalizing...")

	localMTKeys := filepath.Join(currentDir, "mt_keys")
	localCoderKeys := filepath.Join(currentDir, "coder_keys")

	targetMTKeys := filepath.Join(hubDir, "mt_keys")
	targetCoderKeys := filepath.Join(hubDir, "coder_keys")

	_ = os.Remove(targetMTKeys)
	if _, err := os.Stat(localMTKeys); err == nil {
		if err := os.Rename(localMTKeys, targetMTKeys); err != nil {
			fmt.Printf("[!] Error saving mt_keys: %v\n", err)
		} else {
			fmt.Println("Saved MT keys to: .hub-search/mt_keys")
		}
	}

	_ = os.Remove(targetCoderKeys)
	if _, err := os.Stat(localCoderKeys); err == nil {
		if err := os.Rename(localCoderKeys, targetCoderKeys); err != nil {
			fmt.Printf("[!] Error saving coder_keys: %v\n", err)
		} else {
			fmt.Println("Saved Coder keys to: .hub-search/coder_keys")
		}
	}

	historyFile := filepath.Join(hubDir, "history")
	historyTimeStr := endTime.Format("2006-01-02 15:04:05")
	if err := os.WriteFile(historyFile, []byte(historyTimeStr+"\n"), 0644); err != nil {
		fmt.Printf("[!] Error writing history file: %v\n", err)
	} else {
		fmt.Printf("History timestamp saved to %s\n", historyFile)
	}

	if err := os.RemoveAll(currentDir); err != nil {
		fmt.Printf("[!] Warning: Error removing temporary directory .current: %v\n", err)
	}

	fmt.Println(strings.Repeat("=", 50))
	fmt.Printf("Task Complete in %.2f seconds.\n", duration)

}
