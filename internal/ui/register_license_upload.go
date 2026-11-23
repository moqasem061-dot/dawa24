package ui

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// MaxRegistrationLicenseBytes caps the licence a not-yet-registered visitor may
// attach. The general 50 MB upload limit is meant for signed-in users; an
// anonymous form must not be able to park large files on the server.
const MaxRegistrationLicenseBytes = 10 * 1024 * 1024

const registrationLicenseCategory = "licenses"

// storeRegistrationLicense saves the optional licence attachment of a
// registration form. RegisterSubmit calls it only after Turnstile and every
// field check have passed. A missing file is not an error.
func storeRegistrationLicense(r *http.Request) (uploadedFileMeta, error) {
	if _, header, err := r.FormFile("license_file"); err == nil && header.Size > MaxRegistrationLicenseBytes {
		return uploadedFileMeta{}, fmt.Errorf("licence file exceeds %d bytes", MaxRegistrationLicenseBytes)
	}
	meta, err := optionalUploadFull(r, "license_file", registrationLicenseCategory)
	if err != nil {
		return uploadedFileMeta{}, err
	}
	if meta.SizeBytes > MaxRegistrationLicenseBytes {
		removeStoredUpload(r.Context(), meta.URL)
		return uploadedFileMeta{}, fmt.Errorf("licence file exceeds %d bytes", MaxRegistrationLicenseBytes)
	}
	return meta, nil
}

// removeStoredUpload deletes a file written by saveUploadedFileFull — the
// original, its image renditions and the object-storage mirror. It accepts only
// a "/uploads/<category>/<name>" URL with a single safe file name, so it can
// never delete outside the upload tree. Failures are logged, not returned: the
// caller is already on an error path.
func removeStoredUpload(ctx context.Context, url string) {
	rest, ok := strings.CutPrefix(url, "/uploads/")
	if !ok {
		return
	}
	category, name, ok := strings.Cut(rest, "/")
	if !ok || category != sanitizeCategory(category) || name == "" ||
		strings.ContainsAny(name, `/\`) || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return
	}
	dir := filepath.Join(GetUploadBaseDir(), category)
	base := strings.TrimSuffix(name, filepath.Ext(name))
	matches, _ := filepath.Glob(filepath.Join(dir, base+"_*"))
	for _, p := range append(matches, filepath.Join(dir, name)) {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			slog.WarnContext(ctx, "upload cleanup failed", "path", p, "error", err)
		}
	}
	if uploadStorageClient != nil {
		if err := uploadStorageClient.Delete(context.WithoutCancel(ctx), category+"/"+name); err != nil {
			slog.WarnContext(ctx, "upload cleanup: object storage delete failed", "key", category+"/"+name, "error", err)
		}
	}
}
