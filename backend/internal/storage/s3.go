// Package storage provides S3 client operations for reading and writing objects.
package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

const (
	// UploadURLExpiration is the duration for presigned upload (PUT) URLs.
	UploadURLExpiration = 15 * time.Minute

	// DownloadURLExpiration is the duration for presigned download (GET) URLs.
	// A download link is a bearer token: whoever holds it can fetch the file.
	// The app asks for a fresh one each time someone downloads or plays, so an
	// hour is plenty and matches the thumbnail links.
	DownloadURLExpiration = time.Hour
)

// headObjectAPI is the subset of the S3 API used by HeadObject. Defining it as
// an interface lets tests exercise the exists/not-found/error mapping without
// network access or valid credentials.
type headObjectAPI interface {
	HeadObject(ctx context.Context, in *s3.HeadObjectInput, optFns ...func(*s3.Options)) (*s3.HeadObjectOutput, error)
}

// S3Client wraps the AWS S3 service client for common operations.
type S3Client struct {
	client *s3.Client
	// headAPI performs HeadObject calls. It defaults to client but can be
	// overridden in tests. When nil, client is used.
	headAPI headObjectAPI
}

var _ MetadataStorage = (*S3Client)(nil)

// NewS3Client creates a new S3Client using the default AWS config.
func NewS3Client(ctx context.Context) (*S3Client, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	c := s3.NewFromConfig(cfg)
	return &S3Client{client: c, headAPI: c}, nil
}

// NewS3ClientWithRegion creates an S3Client bound to the given region without
// requiring live credentials. Presigning is a local operation, so this is
// suitable for tests in other packages that need a usable *S3Client.
func NewS3ClientWithRegion(ctx context.Context, region string) (*S3Client, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, err
	}
	c := s3.NewFromConfig(cfg)
	return &S3Client{client: c, headAPI: c}, nil
}

// GetObject downloads an object from S3 and returns its contents as bytes.
func (c *S3Client) GetObject(ctx context.Context, bucket, key string) ([]byte, error) {
	output, err := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	defer output.Body.Close()

	return io.ReadAll(output.Body)
}

// PutObject uploads data to S3 at the specified bucket and key.
func (c *S3Client) PutObject(ctx context.Context, bucket, key string, data []byte, contentType string) error {
	_, err := c.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
	})
	return err
}

// PutObjectWithMetadata uploads data like PutObject and stores metadata as S3
// user metadata on the object.
func (c *S3Client) PutObjectWithMetadata(ctx context.Context, bucket, key string, data []byte, contentType string, metadata map[string]string) error {
	_, err := c.client.PutObject(ctx, putObjectWithMetadataInput(bucket, key, data, contentType, metadata))
	return err
}

// putObjectWithMetadataInput builds the PutObject request for PutObjectWithMetadata.
func putObjectWithMetadataInput(bucket, key string, data []byte, contentType string, metadata map[string]string) *s3.PutObjectInput {
	return &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentType),
		Metadata:    metadata,
	}
}

// PutFile uploads a local file to S3 without reading it into memory, for large
// files such as stock clips and rendered videos. The file stays open for the
// call so the SDK can seek it to sign and to retry.
func (c *S3Client) PutFile(ctx context.Context, bucket, key, path, contentType string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = c.client.PutObject(ctx, putFileInput(bucket, key, f, contentType))
	return err
}

// putFileInput builds the PutObject request for PutFile.
func putFileInput(bucket, key string, body io.ReadSeeker, contentType string) *s3.PutObjectInput {
	return &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        body,
		ContentType: aws.String(contentType),
	}
}

// DeleteObject removes an object from S3 at the specified bucket and key.
// CopyObject copies one object within a bucket, keeping its content type and
// metadata. Used to attach a user's upload (or a catalog track) to the job
// that uses it, so the render reads a copy under the job's own prefix.
func (c *S3Client) CopyObject(ctx context.Context, bucket, srcKey, dstKey string) error {
	_, err := c.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(bucket),
		Key:        aws.String(dstKey),
		CopySource: aws.String(bucket + "/" + srcKey),
	})
	return err
}

func (c *S3Client) DeleteObject(ctx context.Context, bucket, key string) error {
	_, err := c.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	return err
}

// DeleteObjects removes up to 1000 objects in a single S3 call. Missing keys
// are treated as success by S3, so re-running cleanup is safe (idempotent).
// A nil/empty key list is a no-op.
func (c *S3Client) DeleteObjects(ctx context.Context, bucket string, keys []string) error {
	ids := make([]types.ObjectIdentifier, 0, len(keys))
	for _, k := range keys {
		if k == "" {
			continue
		}
		ids = append(ids, types.ObjectIdentifier{Key: aws.String(k)})
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := c.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: aws.String(bucket),
		Delete: &types.Delete{Objects: ids},
	})
	return err
}

// ListKeys returns every key under prefix, following pagination.
func (c *S3Client) ListKeys(ctx context.Context, bucket, prefix string) ([]string, error) {
	var keys []string
	var token *string
	for {
		out, err := c.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, o := range out.Contents {
			if o.Key != nil {
				keys = append(keys, *o.Key)
			}
		}
		if out.IsTruncated == nil || !*out.IsTruncated {
			return keys, nil
		}
		token = out.NextContinuationToken
	}
}

// ObjectMeta describes an S3 object for upload validation: presence, size,
// and stored content type. Missing keys report Found=false (never an error);
// other failures are returned.
type ObjectMeta struct {
	Found       bool
	Size        int64
	ContentType string
}

func (c *S3Client) ObjectMeta(ctx context.Context, bucket, key string) (ObjectMeta, error) {
	api := c.headAPI
	if api == nil {
		api = c.client
	}
	out, err := api.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isHeadObjectNotFound(err) {
			return ObjectMeta{}, nil
		}
		return ObjectMeta{}, err
	}
	meta := ObjectMeta{Found: true}
	if out.ContentLength != nil {
		meta.Size = *out.ContentLength
	}
	if out.ContentType != nil {
		meta.ContentType = *out.ContentType
	}
	return meta, nil
}

// DeleteObjectVersions permanently removes all versions and delete markers
// under prefix (paginated, ≤1000 IDs per call). On a non-versioned bucket
// the listing is empty and this is a no-op.
func (c *S3Client) DeleteObjectVersions(ctx context.Context, bucket, prefix string) error {
	paginator := s3.NewListObjectVersionsPaginator(c.client, &s3.ListObjectVersionsInput{
		Bucket: aws.String(bucket),
		Prefix: aws.String(prefix),
	})
	for paginator.HasMorePages() {
		out, err := paginator.NextPage(ctx)
		if err != nil {
			return err
		}
		var ids []types.ObjectIdentifier
		for _, v := range out.Versions {
			if v.Key != nil && v.VersionId != nil {
				ids = append(ids, types.ObjectIdentifier{Key: v.Key, VersionId: v.VersionId})
			}
		}
		for _, m := range out.DeleteMarkers {
			if m.Key != nil && m.VersionId != nil {
				ids = append(ids, types.ObjectIdentifier{Key: m.Key, VersionId: m.VersionId})
			}
		}
		for len(ids) > 0 {
			n := min(len(ids), 1000)
			if _, err := c.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
				Bucket: aws.String(bucket),
				Delete: &types.Delete{Objects: ids[:n]},
			}); err != nil {
				return err
			}
			ids = ids[n:]
		}
	}
	return nil
}

// HeadObject reports whether an object exists at the specified bucket and key.
// It returns (true, nil) when the object exists, (false, nil) when it does not,
// and (false, err) for any other error.
//
// S3 returns 403 Forbidden (instead of 404 NotFound) for a missing key when the
// caller lacks s3:ListBucket on the bucket — which is the common case for an
// object-scoped role (arn:.../bucket/*). For an existence check that must
// therefore be treated as "not found" so the caller can proceed (a genuine
// permission problem on an existing object surfaces later as a Get/Put
// failure with a clearer message).
func (c *S3Client) HeadObject(ctx context.Context, bucket, key string) (bool, error) {
	api := c.headAPI
	if api == nil {
		api = c.client
	}
	_, err := api.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isHeadObjectNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// HeadObjectWithMetadata returns an object's user metadata. exists is false when
// the object is missing, with the same not-found mapping as HeadObject. S3
// returns metadata keys in lowercase.
func (c *S3Client) HeadObjectWithMetadata(ctx context.Context, bucket, key string) (metadata map[string]string, exists bool, err error) {
	api := c.headAPI
	if api == nil {
		api = c.client
	}
	out, err := api.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isHeadObjectNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return out.Metadata, true, nil
}

// isHeadObjectNotFound reports whether err from HeadObject means "no such
// object" rather than a real failure. It covers:
//
//   - the modeled *types.NotFound / *types.NoSuchKey shapes,
//   - Smithy APIError codes "NotFound" / "NoSuchKey" / "NoSuchBucket" (the
//     shape the SDK actually returns for a missing key — HeadObject has no
//     response body, so the typed NotFound is rarely produced), and
//   - "Forbidden" / "AccessDenied" / "AccessForbidden", which S3 returns for a
//     missing key when the caller lacks s3:ListBucket (see HeadObject docs).
func isHeadObjectNotFound(err error) bool {
	var notFound *types.NotFound
	if errors.As(err, &notFound) {
		return true
	}
	var noSuchKey *types.NoSuchKey
	if errors.As(err, &noSuchKey) {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NotFound", "NoSuchKey", "NoSuchBucket",
			"Forbidden", "AccessDenied", "AccessForbidden", "403":
			return true
		}
	}
	return false
}

// ObjectStatus describes where an S3 object physically lives, used to decide
// whether a presigned download URL will work or the object must first be
// restored from archival storage.
type ObjectStatus struct {
	// StorageClass is the S3 storage class (e.g. "STANDARD", "GLACIER",
	// "DEEP_ARCHIVE"). Empty means unreported — treat as standard.
	StorageClass string
	// Restore is the raw x-amz-restore header value ("" when absent), e.g.
	// `ongoing-request="true"` while a restore is in progress or
	// `ongoing-request="false", expiry-date="..."` once a restored copy
	// is available for download.
	Restore string
}

// Archived reports whether the object sits in archival storage and therefore
// cannot be downloaded directly. Glacier Instant Retrieval is intentionally
// excluded: it serves GETs without restoration.
func (s ObjectStatus) Archived() bool {
	switch s.StorageClass {
	case string(types.ObjectStorageClassGlacier), string(types.ObjectStorageClassDeepArchive):
		return true
	}
	return false
}

// RestoreInProgress reports whether a previously requested restore is still
// running (the object becomes downloadable once it completes).
func (s ObjectStatus) RestoreInProgress() bool {
	return strings.Contains(s.Restore, `ongoing-request="true"`)
}

// Downloadable reports whether a presigned GET URL will work right now: any
// non-archived object, or an archived one with a completed restore.
func (s ObjectStatus) Downloadable() bool {
	if s.RestoreInProgress() {
		return false
	}
	if s.Archived() {
		// Archived with no restore header at all: no usable copy.
		// A completed restore carries ongoing-request="false".
		return strings.Contains(s.Restore, `ongoing-request="false"`)
	}
	return true
}

// ObjectStatus returns the storage status of the object at bucket/key.
// A missing object yields a not-found error (use errors.Is NotFound checks
// at the call site as needed).
func (c *S3Client) ObjectStatus(ctx context.Context, bucket, key string) (ObjectStatus, error) {
	out, err := c.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return ObjectStatus{}, err
	}
	st := ObjectStatus{StorageClass: string(out.StorageClass)}
	if out.Restore != nil {
		st.Restore = *out.Restore
	}
	return st, nil
}

// IsNotFound reports whether err from an S3 read means the object does not
// exist (as opposed to a real failure).
func IsNotFound(err error) bool {
	return isHeadObjectNotFound(err)
}

// restoreCopyDays is how long a restored (downloadable) copy of an archived
// object is kept before S3 drops it back to archival storage.
const restoreCopyDays = 7

// RestoreObject requests restoration of an archived object with Standard
// retrieval (typically minutes to hours). It is a no-op for objects that
// already have a usable copy; S3 returns RestoreAlreadyInProgress in that
// case, which is swallowed here.
func (c *S3Client) RestoreObject(ctx context.Context, bucket, key string) error {
	days := int32(restoreCopyDays)
	_, err := c.client.RestoreObject(ctx, &s3.RestoreObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		RestoreRequest: &types.RestoreRequest{
			Days: &days,
			GlacierJobParameters: &types.GlacierJobParameters{
				Tier: types.TierStandard,
			},
		},
	})
	if err != nil {
		// S3 reports a concurrent restore as the unmodeled
		// RestoreAlreadyInProgress API error: just as good as success.
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "RestoreAlreadyInProgress" {
			return nil
		}
		return err
	}
	return nil
}
func (c *S3Client) GenerateUploadURL(ctx context.Context, bucket, key, contentType string, expiration time.Duration) (string, error) {
	presignClient := s3.NewPresignClient(c.client)
	request, err := presignClient.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
	}, s3.WithPresignExpires(expiration))
	if err != nil {
		return "", err
	}
	return request.URL, nil
}

// GenerateSizedUploadURL creates a presigned PUT URL that signs Content-Length.
// S3 then rejects (403 SignatureDoesNotMatch) any body of a different size, so
// the cap the API checked before signing is enforced by S3 itself.
func (c *S3Client) GenerateSizedUploadURL(ctx context.Context, bucket, key, contentType string, size int64, expiration time.Duration) (string, error) {
	presignClient := s3.NewPresignClient(c.client)
	request, err := presignClient.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(expiration))
	if err != nil {
		return "", err
	}
	return request.URL, nil
}

// GenerateDownloadURL creates a presigned GET URL for downloading a file from S3.
// The URL expires after the specified duration (DownloadURLExpiration, one hour, for video downloads).
func (c *S3Client) GenerateDownloadURL(ctx context.Context, bucket, key string, expiration time.Duration) (string, error) {
	presignClient := s3.NewPresignClient(c.client)
	request, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(expiration))
	if err != nil {
		return "", err
	}
	return request.URL, nil
}

// DownloadToFile streams an object to a local file without holding it in
// memory, for large sources such as uploaded videos.
func (c *S3Client) DownloadToFile(ctx context.Context, bucket, key, path string) error {
	out, err := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return err
	}
	defer out.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, out.Body); err != nil {
		f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}

// GenerateAttachmentURL creates a presigned GET URL that makes the browser
// save the file under filename instead of showing it. The name is reduced to
// safe characters because it goes into a response header.
func (c *S3Client) GenerateAttachmentURL(ctx context.Context, bucket, key, filename string, expiration time.Duration) (string, error) {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		}
		return '_'
	}, filename)
	presignClient := s3.NewPresignClient(c.client)
	request, err := presignClient.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(bucket),
		Key:                        aws.String(key),
		ResponseContentDisposition: aws.String(fmt.Sprintf(`attachment; filename="%s"`, safe)),
	}, s3.WithPresignExpires(expiration))
	if err != nil {
		return "", err
	}
	return request.URL, nil
}
