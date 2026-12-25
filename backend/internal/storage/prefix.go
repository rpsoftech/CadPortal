package storage

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// Prefixed keeps every object of this installation under one folder of a bucket that another
// installation also uses (a test copy beside staging, say): with S3_KEY_PREFIX=test/ a design photo
// is stored as test/media/... . The keys in the database stay without the folder, so the folder is
// part of the installation, like the bucket: change it and the stored files are no longer found.
type Prefixed struct {
	Store
	Prefix string
}

var prefixRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}/$`)

// CleanPrefix checks an S3_KEY_PREFIX value: one folder name of letters, digits, - and _, with or
// without the closing slash. Empty means no folder.
func CleanPrefix(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", nil
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	if !prefixRE.MatchString(p) {
		return "", fmt.Errorf("S3_KEY_PREFIX %q must be one folder name of letters, digits, - and _ (like test/)", strings.TrimSpace(p))
	}
	return p, nil
}

// WithPrefix wraps s so every key gets prefix; an empty prefix returns s as it is.
func WithPrefix(s Store, prefix string) Store {
	if prefix == "" || s == nil {
		return s
	}
	return &Prefixed{Store: s, Prefix: prefix}
}

func (p *Prefixed) Put(ctx context.Context, key string, r io.Reader) error {
	return p.Store.Put(ctx, p.Prefix+key, r)
}

func (p *Prefixed) Delete(ctx context.Context, key string) error {
	return p.Store.Delete(ctx, p.Prefix+key)
}

func (p *Prefixed) PresignGet(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	return p.Store.PresignGet(ctx, p.Prefix+key, filename, ttl)
}

func (p *Prefixed) PutMedia(ctx context.Context, key, contentType string, r io.Reader) error {
	return p.Store.PutMedia(ctx, p.Prefix+key, contentType, r)
}

func (p *Prefixed) PresignView(ctx context.Context, key, contentType string, ttl time.Duration) (string, error) {
	return p.Store.PresignView(ctx, p.Prefix+key, contentType, ttl)
}

func (p *Prefixed) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	return p.Store.Get(ctx, p.Prefix+key)
}
