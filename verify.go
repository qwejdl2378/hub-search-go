package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model     string        `json:"model"`
	Messages  []chatMessage `json:"messages"`
	MaxTokens int           `json:"max_tokens"`
}

type verifySingleResult struct {
	Key     string
	Success bool
	Msg     string
}

type verifyBothResult struct {
	Key         string
	MTResult    verifySingleResult
	CoderResult verifySingleResult
}

func verifyMtPlus(apiKey, promptContent string) (string, bool, string) {
	apiURL := "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions"

	reqBody := chatRequest{
		Model: "qwen-mt-plus",
		Messages: []chatMessage{
			{Role: "user", Content: promptContent},
		},
		MaxTokens: 1,
	}

	jsonBytes, err := json.Marshal(reqBody)
	if err != nil {
		return apiKey, false, fmt.Sprintf("Invalid: json marshal failed: %v", err)
	}

	req, err := http.NewRequest("POST", apiURL, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return apiKey, false, fmt.Sprintf("Invalid: http request create failed: %v", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return apiKey, false, fmt.Sprintf("Invalid: network error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 200 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.ReplaceAll(string(bodyBytes), "\n", " ")
		return apiKey, true, msg
	}

	bodyBytes, _ := io.ReadAll(resp.Body)
	errMsg := strings.ReplaceAll(string(bodyBytes), "\n", " ")
	return apiKey, false, fmt.Sprintf("Invalid: HTTP %d: %s", resp.StatusCode, errMsg)
}

func verifyCoder(apiKey string) (string, bool, string) {
	apiURL := "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions"

	reqBody := chatRequest{
		Model: "qwen3-coder-plus",
		Messages: []chatMessage{
			{Role: "system", Content: "You are a helpful assistant."},
			{Role: "user", Content: "请编写一个Python函数，返回Hello World"},
		},
		MaxTokens: 1,
	}

	jsonBytes, err := json.Marshal(reqBody)
	if err != nil {
		return apiKey, false, fmt.Sprintf("Invalid: json marshal failed: %v", err)
	}

	req, err := http.NewRequest("POST", apiURL, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return apiKey, false, fmt.Sprintf("Invalid: http request create failed: %v", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return apiKey, false, fmt.Sprintf("Invalid: network error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 200 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		msg := strings.ReplaceAll(string(bodyBytes), "\n", " ")
		return apiKey, true, msg
	}

	bodyBytes, _ := io.ReadAll(resp.Body)
	errMsg := strings.ReplaceAll(string(bodyBytes), "\n", " ")
	return apiKey, false, fmt.Sprintf("Invalid: HTTP %d: %s", resp.StatusCode, errMsg)
}

func verifyBoth(key, promptContent string) verifyBothResult {
	_, mtSuccess, mtMsg := verifyMtPlus(key, promptContent)
	_, coderSuccess, coderMsg := verifyCoder(key)

	return verifyBothResult{
		Key: key,
		MTResult: verifySingleResult{
			Key:     key,
			Success: mtSuccess,
			Msg:     mtMsg,
		},
		CoderResult: verifySingleResult{
			Key:     key,
			Success: coderSuccess,
			Msg:     coderMsg,
		},
	}
}

func runVerify(inputFile, outputDir string, threads int, promptFile string, r2Client *R2Client, verbose bool) {
	if _, err := os.Stat(inputFile); os.IsNotExist(err) {
		fmt.Printf("Error: Input file '%s' not found.\n", inputFile)
		os.Exit(1)
	}

	promptContent := "hi"
	if promptFile != "" {
		if _, err := os.Stat(promptFile); os.IsNotExist(err) {
			fmt.Printf("Error: Prompt file '%s' not found.\n", promptFile)
			os.Exit(1)
		}
		bytes, err := os.ReadFile(promptFile)
		if err != nil {
			fmt.Printf("Error reading prompt file: %v\n", err)
			os.Exit(1)
		}
		promptContent = string(bytes)
		fmt.Printf("Using custom prompt from %s (%d chars)\n", promptFile, len(promptContent))
	}

	fileBytes, err := os.ReadFile(inputFile)
	if err != nil {
		fmt.Printf("Error reading input file: %v\n", err)
		os.Exit(1)
	}

	lines := strings.Split(string(fileBytes), "\n")
	var keys []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			keys = append(keys, line)
		}
	}

	fmt.Printf("Loaded %d keys from %s. Verifying with %d threads...\n", len(keys), inputFile, threads)

	jobsChan := make(chan string, len(keys))
	resultsChan := make(chan verifyBothResult, len(keys))

	// Start workers
	var wg sync.WaitGroup
	for w := 0; w < threads; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for key := range jobsChan {
				resultsChan <- verifyBoth(key, promptContent)
			}
		}()
	}

	// Send jobs
	for _, key := range keys {
		jobsChan <- key
	}
	close(jobsChan)

	// We can close resultsChan once all workers are done
	// But we can also read concurrently. Let's wait in a separate goroutine and close resultsChan.
	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var validMTKeys []string
	var validCoderKeys []string

	i := 1
	for res := range resultsChan {
		var statusParts []string
		if res.MTResult.Success {
			validMTKeys = append(validMTKeys, res.Key)
			statusParts = append(statusParts, "MT✓")
		} else {
			statusParts = append(statusParts, "MT✗")
		}

		if res.CoderResult.Success {
			validCoderKeys = append(validCoderKeys, res.Key)
			statusParts = append(statusParts, "Coder✓")
		} else {
			statusParts = append(statusParts, "Coder✗")
		}

		shortKey := res.Key
		if len(shortKey) > 10 {
			shortKey = shortKey[:10]
		}

		fmt.Printf("[%d/%d] %s... : %s\n", i, len(keys), shortKey, strings.Join(statusParts, " | "))
		if verbose {
			fmt.Printf("%s: MT: %s\n", res.Key, res.MTResult.Msg)
			fmt.Printf("%s: Coder: %s\n", res.Key, res.CoderResult.Msg)
		}
		i++
	}

	fmt.Printf("\nVerification complete.\n")
	fmt.Printf("  MT Plus valid: %d\n", len(validMTKeys))
	fmt.Printf("  Coder valid: %d\n", len(validCoderKeys))

	var mtOutput string
	var coderOutput string

	if outputDir != "" {
		mtOutput = filepath.Join(outputDir, "mt_keys")
		coderOutput = filepath.Join(outputDir, "coder_keys")
	} else {
		mtOutput = "mt_keys"
		coderOutput = "coder_keys"
	}

	if len(validMTKeys) > 0 {
		f, err := os.Create(mtOutput)
		if err == nil {
			for _, k := range validMTKeys {
				_, _ = f.WriteString(k + "\n")
			}
			_ = f.Close()
			fmt.Printf("MT valid keys saved to: %s\n", mtOutput)

			if r2Client != nil {
				r2Key := "mt_keys"
				fmt.Printf("Uploading MT valid keys to Cloudflare R2 bucket as key: %s ...\n", r2Key)
				if err := r2Client.UploadFile(context.Background(), mtOutput, r2Key); err != nil {
					fmt.Printf("[!] Failed to upload MT valid keys to R2: %v\n", err)
				} else {
					fmt.Println("Upload successful.")
				}
			}
		} else {
			fmt.Printf("Error creating MT output file: %v\n", err)
		}
	}

	if len(validCoderKeys) > 0 {
		f, err := os.Create(coderOutput)
		if err == nil {
			for _, k := range validCoderKeys {
				_, _ = f.WriteString(k + "\n")
			}
			_ = f.Close()
			fmt.Printf("Coder valid keys saved to: %s\n", coderOutput)

			if r2Client != nil {
				r2Key := "coder_keys"
				fmt.Printf("Uploading Coder valid keys to Cloudflare R2 bucket as key: %s ...\n", r2Key)
				if err := r2Client.UploadFile(context.Background(), coderOutput, r2Key); err != nil {
					fmt.Printf("[!] Failed to upload Coder valid keys to R2: %v\n", err)
				} else {
					fmt.Println("Upload successful.")
				}
			}
		} else {
			fmt.Printf("Error creating Coder output file: %v\n", err)
		}
	}

	if len(validMTKeys) == 0 && len(validCoderKeys) == 0 {
		fmt.Println("No valid keys found.")
	}
}
