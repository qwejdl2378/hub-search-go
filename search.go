package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type GitHubSearchResult struct {
	TotalCount int          `json:"total_count"`
	Items      []GitHubItem `json:"items"`
}

type GitHubItem struct {
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	Path    string `json:"path"`
	HtmlUrl string `json:"html_url"`
	Url     string `json:"url"`
}

func searchGitHub(query, token, sort, order string, perPage, page int) (*GitHubSearchResult, error) {
	baseURL := "https://api.github.com/search/code"
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}

	q := u.Query()
	q.Set("q", query)
	q.Set("sort", sort)
	q.Set("order", order)
	q.Set("per_page", strconv.Itoa(perPage))
	q.Set("page", strconv.Itoa(page))
	u.RawQuery = q.Encode()

	maxRetries := 3
	var lastErr error

	for attempt := 0; attempt < maxRetries; attempt++ {
		req, err := http.NewRequest("GET", u.String(), nil)
		if err != nil {
			return nil, err
		}

		req.Header.Set("Accept", "application/vnd.github.v3+json")
		if token != "" {
			req.Header.Set("Authorization", "token "+token)
		} else if attempt == 0 {
			fmt.Println("Warning: No GITHUB_TOKEN provided. Rate limits will be very low (10 requests/minute).")
		}

		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			fmt.Printf("[!] Network error: %v. Retrying in %ds...\n", err, 1<<attempt)
			time.Sleep(time.Duration(1<<attempt) * time.Second)
			continue
		}

		defer resp.Body.Close()

		if resp.StatusCode == 200 {
			var result GitHubSearchResult
			bodyBytes, err := io.ReadAll(resp.Body)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(bodyBytes, &result); err != nil {
				return nil, err
			}
			return &result, nil
		} else if resp.StatusCode >= 500 && resp.StatusCode < 600 {
			fmt.Printf("[!] Server Error %d. Retrying in %ds...\n", resp.StatusCode, 1<<attempt)
			time.Sleep(time.Duration(1<<attempt) * time.Second)
			continue
		} else if resp.StatusCode == 403 {
			bodyBytes, _ := io.ReadAll(resp.Body)
			return nil, fmt.Errorf("error 403: Rate limit exceeded or forbidden: %s", string(bodyBytes))
		} else if resp.StatusCode == 422 {
			bodyBytes, _ := io.ReadAll(resp.Body)
			return nil, fmt.Errorf("error 422: Validation failed (likely query syntax): %s", string(bodyBytes))
		} else {
			bodyBytes, _ := io.ReadAll(resp.Body)
			return nil, fmt.Errorf("error %d: %s", resp.StatusCode, string(bodyBytes))
		}
	}

	return nil, fmt.Errorf("max retries exceeded: %w", lastErr)
}

func getFileContent(apiURL, token string) (string, error) {
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return "", err
	}

	req.Header.Set("Accept", "application/vnd.github.v3.raw")
	if token != "" {
		req.Header.Set("Authorization", "token "+token)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == 200 {
		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			return "", err
		}
		return string(bodyBytes), nil
	}
	return "", fmt.Errorf("failed to fetch content, status: %d", resp.StatusCode)
}

func fetchAllPages(query, token string, limit int) ([]GitHubItem, int, error) {
	var allItems []GitHubItem
	currentPage := 1
	totalCount := 0

	for len(allItems) < limit {
		remaining := limit - len(allItems)
		currentBatch := remaining
		if currentBatch > 100 {
			currentBatch = 100
		}

		res, err := searchGitHub(query, token, "indexed", "desc", currentBatch, currentPage)
		if err != nil {
			return nil, 0, err
		}
		if res == nil {
			break
		}
		totalCount = res.TotalCount
		if len(res.Items) == 0 {
			break
		}

		allItems = append(allItems, res.Items...)

		if len(res.Items) < currentBatch {
			break
		}

		currentPage++
		if len(allItems) < limit {
			time.Sleep(1500 * time.Millisecond)
		}
	}

	return allItems, totalCount, nil
}

func getRelativePath(localPath string) string {
	cwd, err := os.Getwd()
	if err != nil {
		return localPath
	}
	rel, err := filepath.Rel(cwd, localPath)
	if err != nil {
		return localPath
	}
	return rel
}

func runSearch(query string, limit int, regexStr string, enum bool, outputDir string, r2Client *R2Client) {
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		fmt.Println("Error: GITHUB_TOKEN environment variable is required.")
		fmt.Println("Please set it before running:")
		fmt.Println("  export GITHUB_TOKEN='your_github_personal_access_token'")
		os.Exit(1)
	}

	if enum {
		var outputFilePath string
		if outputDir != "" {
			if err := os.MkdirAll(outputDir, 0755); err != nil {
				fmt.Printf("Error creating output directory: %v\n", err)
				os.Exit(1)
			}
			outputFilePath = filepath.Join(outputDir, "results.txt")
			fmt.Println("Starting enumeration search mode (Task managed).")
		} else {
			timestamp := time.Now().Format("2006-01-02_15_04_05")
			if err := os.MkdirAll(timestamp, 0755); err != nil {
				fmt.Printf("Error creating timestamp directory: %v\n", err)
				os.Exit(1)
			}
			outputFilePath = filepath.Join(timestamp, "results.txt")
			fmt.Println("Starting enumeration search mode.")
		}

		fmt.Printf("Results will be saved to: %s\n", outputFilePath)

		// a-z0-9, but skip 'x'
		suffixes := "abcdefghijklmnopqrstuvwyz0123456789"

		f, err := os.Create(outputFilePath)
		if err != nil {
			fmt.Printf("Error creating results file: %v\n", err)
			os.Exit(1)
		}

		_, _ = f.WriteString(fmt.Sprintf("Search started at %s\n", time.Now().Format(time.RFC3339)))
		_, _ = f.WriteString(fmt.Sprintf("Base Query: %s\n", query))
		_, _ = f.WriteString(strings.Repeat("=", 60) + "\n\n")

		for _, char := range suffixes {
			subQuery := query + string(char)
			fmt.Printf("Querying: %s ...\n", subQuery)
			_, _ = f.WriteString(fmt.Sprintf("Query: %s\n", subQuery))
			_, _ = f.WriteString(strings.Repeat("-", 20) + "\n")

			items, totalCount, err := fetchAllPages(subQuery, token, limit)
			if err != nil {
				fmt.Printf("[!] Error fetching pages for query %s: %v\n", subQuery, err)
				_, _ = f.WriteString(fmt.Sprintf("  [!] Search failed: %v\n\n", err))
				continue
			}

			_, _ = f.WriteString(fmt.Sprintf("Found %d matches (fetched top %d):\n", totalCount, len(items)))

			if len(items) == 0 {
				_, _ = f.WriteString("  No results.\n")
			}

			for _, item := range items {
				repoName := item.Repository.FullName
				if repoName == "" {
					repoName = "Unknown Repo"
				}
				filePath := item.Path
				if filePath == "" {
					filePath = "Unknown Path"
				}
				apiURL := item.Url

				_, _ = f.WriteString(fmt.Sprintf("  [-] Repo: %s\n", repoName))
				_, _ = f.WriteString(fmt.Sprintf("      File: %s\n", filePath))

				if apiURL != "" {
					content, err := getFileContent(apiURL, token)
					if err == nil {
						_, _ = f.WriteString("      Content:\n")
						_, _ = f.WriteString("      " + strings.Repeat("=", 10) + " START " + strings.Repeat("=", 10) + "\n")
						lines := strings.Split(content, "\n")
						for _, line := range lines {
							_, _ = f.WriteString(fmt.Sprintf("      %s\n", line))
						}
						_, _ = f.WriteString("      " + strings.Repeat("=", 10) + "  END  " + strings.Repeat("=", 10) + "\n")
					} else {
						_, _ = f.WriteString("      [!] Could not fetch content.\n")
					}
				}

				_, _ = f.WriteString("\n" + strings.Repeat("-", 40) + "\n")
			}

			_, _ = f.WriteString("\n")
			time.Sleep(2100 * time.Millisecond)
		}

		_ = f.Close()
		fmt.Printf("\nEnumeration search complete. Check %s\n", outputFilePath)

		return
	}

	// Default single query behavior
	fmt.Printf("Searching GitHub for: '%s'...\n", query)

	items, totalCount, err := fetchAllPages(query, token, limit)
	if err != nil {
		fmt.Printf("Error performing search: %v\n", err)
		os.Exit(1)
	}

	if len(items) > 0 {
		fmt.Printf("\nFound approx %d results via API. Processing top %d for detailed check...\n\n", totalCount, len(items))

		foundMatches := false
		var regex *regexp.Regexp
		if regexStr != "" {
			var err error
			regex, err = regexp.Compile(regexStr)
			if err != nil {
				fmt.Printf("Invalid regex expression: %v\n", err)
				os.Exit(1)
			}
		}

		for _, item := range items {
			repoName := item.Repository.FullName
			if repoName == "" {
				repoName = "Unknown Repo"
			}
			filePath := item.Path
			if filePath == "" {
				filePath = "Unknown Path"
			}
			htmlURL := item.HtmlUrl
			if htmlURL == "" {
				htmlURL = "#"
			}
			apiURL := item.Url

			if regex != nil {
				if apiURL == "" {
					continue
				}
				content, err := getFileContent(apiURL, token)
				if err == nil {
					matches := regex.FindAllString(content, -1)
					if len(matches) > 0 {
						foundMatches = true
						fmt.Printf("[*] MATCH FOUND in %s\n", repoName)
						fmt.Printf("    File: %s\n", filePath)
						fmt.Printf("    Link: %s\n", htmlURL)
						fmt.Printf("    Matches: %v\n", matches)
						fmt.Println(strings.Repeat("-", 40))
					}
				}
			} else {
				foundMatches = true
				fmt.Printf("[-] Repo: %s\n", repoName)
				fmt.Printf("    File: %s\n", filePath)
				fmt.Printf("    Link: %s\n", htmlURL)
				fmt.Println(strings.Repeat("-", 40))
			}
		}

		if !foundMatches {
			if regexStr != "" {
				fmt.Println("No files matched the provided regex within the search results.")
			} else {
				fmt.Println("No results found.")
			}
		}
	} else {
		fmt.Println("No items found.")
	}
}
