package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const folder = "days/"

// archive is the bucket the collector writes one object per day to.
type archive struct {
	client *minio.Client
	bucket string
	// resource is the bucket's name in loco.yaml.
	resource string
}

func openArchive() (*archive, error) {
	endpoint, err := url.Parse(os.Getenv("S3_ENDPOINT"))
	if err != nil || endpoint.Host == "" {
		return nil, fmt.Errorf("S3_ENDPOINT %q is not a URL", os.Getenv("S3_ENDPOINT"))
	}
	client, err := minio.New(endpoint.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(os.Getenv("S3_ACCESS_KEY_ID"), os.Getenv("S3_SECRET_ACCESS_KEY"), ""),
		Secure:       endpoint.Scheme == "https",
		Region:       os.Getenv("S3_REGION"),
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, fmt.Errorf("create S3 client: %w", err)
	}
	return &archive{client: client, bucket: os.Getenv("S3_BUCKET"), resource: os.Getenv("BUCKET_RESOURCE")}, nil
}

// read returns a catalog of every day in the bucket, downloading only the days that changed since the
// previous catalog. The span's peer.service names the bucket, which draws the line to it on Loco's
// service map.
func (a *archive) read(ctx context.Context, previous *catalog) (*catalog, error) {
	ctx, span := otel.Tracer("tremor").Start(ctx, "read archive",
		trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attribute.String("peer.service", a.resource)))
	defer span.End()
	next, err := a.readDays(ctx, previous)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return next, nil
}

func (a *archive) readDays(ctx context.Context, previous *catalog) (*catalog, error) {
	known := map[string]day{}
	if previous != nil {
		known = previous.days
	}
	next := &catalog{days: map[string]day{}}
	downloaded := 0
	for object := range a.client.ListObjectsIter(ctx, a.bucket, minio.ListObjectsOptions{Prefix: folder}) {
		if object.Err != nil {
			return nil, fmt.Errorf("list days: %w", object.Err)
		}
		if object.LastModified.After(next.updatedAt) {
			next.updatedAt = object.LastModified
		}
		if same, ok := known[object.Key]; ok && same.etag == object.ETag {
			next.days[object.Key] = same
			continue
		}
		quakes, err := a.download(ctx, object.Key)
		if err != nil {
			return nil, err
		}
		next.days[object.Key] = day{etag: object.ETag, quakes: quakes}
		downloaded++
	}
	if downloaded > 0 {
		slog.InfoContext(ctx, "read the archive", "days", len(next.days), "downloaded", downloaded)
	}
	return next, nil
}

func (a *archive) download(ctx context.Context, key string) ([]quake, error) {
	object, err := a.client.GetObject(ctx, a.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", key, err)
	}
	defer object.Close()
	var quakes []quake
	if err = json.NewDecoder(object).Decode(&quakes); err != nil {
		return nil, fmt.Errorf("decode %s: %w", key, err)
	}
	return quakes, nil
}
