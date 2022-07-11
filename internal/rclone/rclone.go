// Package rclone contains some methods for using rclone
package rclone

import (
	"compress/gzip"
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"git.sr.ht/~ethanmdavidson/when2water/internal/observe"
	"github.com/pkg/errors"
	// including all backends adds ~25MB to the binary, so for now
	// I'm only including the ones I need.
	//_ "github.com/rclone/rclone/backend/all"
	_ "github.com/rclone/rclone/backend/b2"
	_ "github.com/rclone/rclone/backend/local"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/operations"
)

// UploadToBucket copies the given local file to any remote backend supported
// by rclone. rclone is used to copy the local file to the backend named "w2w",
// so that backend will need to be present either in the rclone config file
// or by setting environment variables. For example, to upload to BackBlaze B2,
// set the following env vars:
// RCLONE_CONFIG_W2W_TYPE=b2
// RCLONE_CONFIG_W2W_ACCOUNT=<App Key ID>
// RCLONE_CONFIG_W2W_KEY=<App Key Secret>
// The bucket name "when2water" is always used. I need to make this configurable
// at some point.
func UploadToBucket(obs *observe.Observer, filename string) error {
	backendType := strings.TrimSpace(os.Getenv("RCLONE_CONFIG_W2W_TYPE"))
	if backendType == "" {
		obs.Log.Info().Msg("Skipping upload because RCLONE_CONFIG_W2W_TYPE is not set")
		return nil
	}
	obs.Log.Debug().Msgf("Attempting upload to backend type %s", backendType)

	file, err := os.Open(filename)
	if err != nil {
		return errors.Wrap(err, "unable to open file to upload")
	}
	defer func(file *os.File) {
		err := file.Close()
		if err != nil {
			obs.ReportErrorf(err, "Failed to close %s", filename)
		}
	}(file)

	//checksum
	hash := sha1.New()
	_, err = io.Copy(hash, file)
	if err != nil {
		obs.ReportErrorf(err, "Failed to calculate hash of %s", filename)
	}
	checksum := fmt.Sprintf("%x", hash.Sum(nil))
	obs.Log.Debug().Msgf("File %s has sha1 %s", filename, checksum)

	fsrc, err := fs.NewFs(context.TODO(), ".")
	if err != nil {
		return errors.Wrap(err, "unable to open rclone fs for local")
	}
	fdst, err := fs.NewFs(context.TODO(), "w2w:when2water")
	if err != nil {
		return errors.Wrap(err, "unable to open rclone fs for remote")
	}

	xferCtx, xferCancel := context.WithTimeout(context.Background(), 90*time.Second)
	err = operations.CopyFile(xferCtx, fdst, fsrc, filename, filename)
	xferCancel()
	if err != nil {
		return errors.Wrap(err, "unable to transfer file")
	}

	obs.Log.Info().Msgf("Uploaded object")
	return nil
}

// DownloadFromBucket uses rclone to copy the file with the given name
// from a configured backend. rclone looks for a backend named "w2w",
// so that backend will need to be present either in the rclone config file
// or by setting environment variables. For example, to upload to BackBlaze B2,
// set the following env vars:
// RCLONE_CONFIG_W2W_TYPE=b2
// RCLONE_CONFIG_W2W_ACCOUNT=<App Key ID>
// RCLONE_CONFIG_W2W_KEY=<App Key Secret>
// The bucket name "when2water" is always used. I need to make this configurable
// at some point.
// If filename ends in '.gz' this method will also create an expanded copy
// with '.gz' removed from the filename
func DownloadFromBucket(obs *observe.Observer, filename string) error {
	backendType := strings.TrimSpace(os.Getenv("RCLONE_CONFIG_W2W_TYPE"))
	if backendType == "" {
		return errors.New("unable to download file because RCLONE_CONFIG_W2W_TYPE is not set")
	}
	obs.Log.Debug().Msgf("Attempting download from backend type %s", backendType)

	fdst, err := fs.NewFs(context.TODO(), ".")
	if err != nil {
		return errors.Wrap(err, "unable to open rclone fs for local")
	}
	fsrc, err := fs.NewFs(context.TODO(), "w2w:when2water")
	if err != nil {
		return errors.Wrap(err, "unable to open rclone fs for remote")
	}

	xferCtx, xferCancel := context.WithTimeout(context.Background(), 90*time.Second)
	err = operations.CopyFile(xferCtx, fdst, fsrc, filename, filename)
	xferCancel()
	if err != nil {
		return errors.Wrap(err, "unable to transfer file")
	}

	//checksum
	file, err := os.Open(filename)
	if err != nil {
		return errors.Wrapf(err, "unable to open downloaded file %s", filename)
	}
	defer func(file *os.File) {
		err := file.Close()
		if err != nil {
			obs.ReportErrorf(err, "Unable to close %s", filename)
		}
	}(file)
	hash := sha1.New()
	_, err = io.Copy(hash, file)
	if err != nil {
		return errors.Wrapf(err, "Failed to calculate hash of %s", filename)
	}
	checksum := fmt.Sprintf("%x", hash.Sum(nil))
	obs.Log.Info().Msgf("File %s has sha1 %s", filename, checksum)

	if strings.HasSuffix(filename, ".gz") {
		// file is already open from checksum process, just have to rewind it
		_, err = file.Seek(0, io.SeekStart)
		if err != nil {
			return errors.Wrap(err, "unable to rewind file pointer")
		}
		gzReader, err := gzip.NewReader(file)
		if err != nil {
			return errors.Wrap(err, "unable to create gzip reader")
		}

		expandedFilename := strings.TrimSuffix(filename, ".gz")
		obs.Log.Debug().Msgf("unzipping into file %s", expandedFilename)
		expandedFile, err := os.Create(expandedFilename)
		if err != nil {
			return errors.Wrapf(err, "unable to create expanded file %s", expandedFilename)
		}

		_, err = io.Copy(expandedFile, gzReader)
		if err != nil {
			return errors.Wrap(err, "unable to decompress file")
		}
		err = gzReader.Close()
		if err != nil {
			return errors.Wrap(err, "unable to flush/close gzip reader, expanded file may be corrupt")
		}
		err = expandedFile.Close()
		if err != nil {
			return errors.Wrapf(err, "Unable to close expanded file %s", expandedFilename)
		}
	}

	obs.Log.Info().Msgf("Downloaded file successfully")
	return nil
}
