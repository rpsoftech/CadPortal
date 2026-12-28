package storage

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// A view link is signed at the start of a fixed window rather than at the moment it is asked for, so
// every page load in the same window gets the very same address and the browser serves the picture
// from its cache instead of downloading it again (Keyur, Dec 27: the stall's QR pictures loaded from
// the server every time). The link stays good for at least ttl after it is handed out: it is signed
// at the window's start and lives for two windows.

// viewWindow is where the window that holds now starts, for links that should last ttl.
func viewWindow(now time.Time, ttl time.Duration) time.Time {
	if ttl <= 0 {
		ttl = time.Hour
	}
	return now.UTC().Truncate(ttl)
}

// viewLife is how long a link signed at the window's start is good for: two windows, at most the
// 7 days a presigned S3 link may last.
func viewLife(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		ttl = time.Hour
	}
	const max = 7 * 24 * time.Hour
	if 2*ttl > max {
		return max
	}
	return 2 * ttl
}

// viewCacheControl lets the browser keep a viewed picture. Object keys are random and an object never
// changes under its key, so the picture can be kept as long as its address is in use.
func viewCacheControl(ttl time.Duration) string {
	return fmt.Sprintf("private, max-age=%d, immutable", int(viewLife(ttl).Seconds()))
}

// fixedTimePresigner signs every link with one signing time: the window's start.
type fixedTimePresigner struct {
	inner s3.HTTPPresignerV4
	at    time.Time
}

func (p fixedTimePresigner) PresignHTTP(ctx context.Context, creds aws.Credentials, r *http.Request,
	payloadHash, service, region string, _ time.Time, optFns ...func(*v4.SignerOptions),
) (string, http.Header, error) {
	return p.inner.PresignHTTP(ctx, creds, r, payloadHash, service, region, p.at, optFns...)
}
