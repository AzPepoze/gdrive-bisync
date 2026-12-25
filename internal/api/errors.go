package api

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"

	"golang.org/x/oauth2"
	"google.golang.org/api/googleapi"
)

// ErrFileGone means the Drive file is deleted or in the Drive trash.
var ErrFileGone = errors.New("drive file is gone")

// ErrTransferStalled means no data moved within the stall timeout.
var ErrTransferStalled = errors.New("drive transfer stalled")

var rateLimitReasons = map[string]bool{
	"rateLimitExceeded":        true,
	"userRateLimitExceeded":    true,
	"sharingRateLimitExceeded": true,
}

// IsPermanentError reports errors that a retry can't fix.
func IsPermanentError(err error) bool {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) || errors.Is(err, ErrFileGone) || isLoginError(err) {
		return true
	}
	var apiErr *googleapi.Error
	if !errors.As(err, &apiErr) || apiErr.Code < 400 || apiErr.Code >= 500 {
		return false
	}
	return apiErr.Code != http.StatusRequestTimeout && !isRateLimit(apiErr)
}

// IsConnectionError reports errors that affect every Drive request, not one file.
func IsConnectionError(err error) bool {
	if isLoginError(err) {
		return true
	}
	if errors.Is(err, ErrTransferStalled) {
		return false
	}
	var urlErr *url.Error
	var netErr *net.OpError
	return errors.As(err, &urlErr) || errors.As(err, &netErr)
}

func isLoginError(err error) bool {
	var retrieveErr *oauth2.RetrieveError
	if errors.As(err, &retrieveErr) {
		return retrieveErr.Response == nil || retrieveErr.Response.StatusCode < 500
	}
	return hasStatus(err, http.StatusUnauthorized)
}

func isRateLimit(apiErr *googleapi.Error) bool {
	if apiErr.Code == http.StatusTooManyRequests {
		return true
	}
	for _, item := range apiErr.Errors {
		if rateLimitReasons[item.Reason] {
			return true
		}
	}
	return false
}

func hasStatus(err error, code int) bool {
	var apiErr *googleapi.Error
	return errors.As(err, &apiErr) && apiErr.Code == code
}
