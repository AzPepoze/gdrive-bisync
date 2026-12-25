package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/services/logger"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/drive/v3"
)

const tokenFileMode os.FileMode = 0600

func getTokenPath() string {
	return filepath.Join(config.GetConfigDir(), "token.json")
}

func getCredentialsPath() string {
	return filepath.Join(config.GetConfigDir(), "credentials.json")
}

type AuthorizedUser struct {
	Type         string `json:"type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
}

// Authorize returns an authorized Drive client.
func Authorize(ctx context.Context) (*http.Client, error) {
	tokenPath := getTokenPath()
	b, err := os.ReadFile(tokenPath)
	if err != nil {
		logger.Error("Authentication failed: Could not load token.", "path", tokenPath, "error", err)
		return nil, fmt.Errorf("authentication not configured: %w", err)
	}

	if err := os.Chmod(tokenPath, tokenFileMode); err != nil {
		logger.Warn("Failed to make the token file private", "path", tokenPath, "error", err)
	}

	// The token file is created by this application from a locally configured OAuth client.
	creds, err := google.CredentialsFromJSON(ctx, b, drive.DriveScope) //nolint:staticcheck // trusted local authorized-user credentials
	if err != nil {
		return nil, fmt.Errorf("invalid token file: %w", err)
	}

	return oauth2.NewClient(ctx, creds.TokenSource), nil
}

// SetupAuthentication performs the OAuth2 flow and saves the token.
func SetupAuthentication(ctx context.Context) error {
	logger.Info("--- Google Drive Authentication Setup ---")

	credentialsPath := getCredentialsPath()
	b, err := os.ReadFile(credentialsPath)
	if err != nil {
		logger.Error(fmt.Sprintf("Error: '%s' not found.", credentialsPath))
		fmt.Printf(`
1. Go to the Google Cloud Console: https://console.cloud.google.com/
2. Create a new project or select an existing one.
3. In the library, search for and enable the "Google Drive API".
4. Go to "Credentials" -> "Create Credentials" -> "OAuth client ID".
5. Select "Desktop app" as the application type.
6. Download the JSON file provided after creation.
7. IMPORTANT: Rename the downloaded file to "credentials.json" and place it in:
   - Linux: ~/.config/gdrive-bisync/config/
   - Windows: %%USERPROFILE%%\.config\gdrive-bisync\config\
   - Or in the "config" directory where you run the application.
`)
		return err
	}

	config, err := google.ConfigFromJSON(b, drive.DriveScope)
	if err != nil {
		return fmt.Errorf("unable to parse client secret file to config: %w", err)
	}

	client := getClient(ctx, config)
	if client == nil {
		return fmt.Errorf("failed to get client")
	}

	logger.Info("Authentication successful! Token saved.")
	return nil
}

// getClient uses the config to generate a token, then saves it.
func getClient(ctx context.Context, config *oauth2.Config) *http.Client {

	// Listen on a random free port
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		logger.Error("Failed to start local auth server", "error", err)
		return nil
	}
	defer func() { _ = listener.Close() }()

	// Update redirect URL with the assigned port
	port := listener.Addr().(*net.TCPAddr).Port
	config.RedirectURL = fmt.Sprintf("http://localhost:%d", port)

	codeChan := make(chan string, 1)
	deniedChan := make(chan string, 1)
	mux := http.NewServeMux()
	server := &http.Server{Handler: mux}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if code != "" {
			w.Header().Set("Content-Type", "text/html")
			if _, err := w.Write([]byte("<h1>Authentication Successful!</h1><p>You can close this window and return to the terminal.</p>")); err != nil {
				logger.Warn("Failed to write auth response", "error", err)
			}
			select {
			case codeChan <- code:
			default:
			}
		} else if reason := r.URL.Query().Get("error"); reason != "" {
			w.Header().Set("Content-Type", "text/html")
			if _, err := w.Write([]byte("<h1>Authentication Failed</h1><p>Access was not granted. Return to the terminal.</p>")); err != nil {
				logger.Warn("Failed to write auth response", "error", err)
			}
			select {
			case deniedChan <- reason:
			default:
			}
		} else {
			w.Header().Set("Content-Type", "text/html")
			if _, err := w.Write([]byte("<h1>Authentication Failed</h1><p>No code received.</p>")); err != nil {
				logger.Warn("Failed to write auth response", "error", err)
			}
		}
	})

	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			logger.Error("Auth server error", "error", err)
		}
	}()
	defer func() { _ = server.Shutdown(ctx) }()

	authURL := config.AuthCodeURL("state-token", oauth2.AccessTypeOffline)
	logger.Info("Starting auth server", "port", port)
	fmt.Printf("\nOpening browser for authentication...\nIf it doesn't open, visit this link manually:\n%v\n\n", authURL)

	if err := openBrowser(authURL); err != nil {
		logger.Warn("Failed to open browser", "error", err)
	}

	var authCode string
	select {
	case authCode = <-codeChan:
	case reason := <-deniedChan:
		logger.Error("Google did not grant access", "reason", reason)
		return nil
	}

	tok, err := config.Exchange(ctx, authCode)
	if err != nil {
		logger.Error("Unable to exchange authorization code", "error", err)
		return nil
	}
	if tok.RefreshToken == "" {
		logger.Error("Google returned no refresh token. Remove the app at https://myaccount.google.com/permissions and run --setup again.")
		return nil
	}
	payload := AuthorizedUser{
		Type:         "authorized_user",
		ClientID:     config.ClientID,
		ClientSecret: config.ClientSecret,
		RefreshToken: tok.RefreshToken,
	}

	tokenPath := getTokenPath()
	if err := saveToken(tokenPath, payload); err != nil {
		logger.Error("Unable to cache oauth token", "error", err)
		return nil
	}

	return config.Client(ctx, tok)
}

func saveToken(tokenPath string, payload AuthorizedUser) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := os.WriteFile(tokenPath, encoded, tokenFileMode); err != nil {
		return err
	}
	return os.Chmod(tokenPath, tokenFileMode)
}

func openBrowser(url string) error {
	var cmd string
	var args []string

	switch runtime.GOOS {
	case "windows":
		cmd = "rundll32"
		args = []string{"url.dll,FileProtocolHandler"}
	case "darwin":
		cmd = "open"
	default: // "linux", "freebsd", "openbsd", "netbsd"
		cmd = "xdg-open"
	}
	args = append(args, url)
	return exec.Command(cmd, args...).Start()
}
