package torrent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/anacrolix/chansync/events"
	anacrolix "github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

type (
	// The Client interface describes the torrent-client surface that Engine uses.
	Client interface {
		// AddMagnet should add a torrent identified by the given magnet URI.
		AddMagnet(uri string) (Torrent, error)
		// AddTorrent should add a torrent from the given metainfo.
		AddTorrent(mi *metainfo.MetaInfo) (Torrent, error)
		// Torrent should return the tracked torrent with the given info hash,
		// or (nil, false) when no such torrent is tracked.
		Torrent(hash metainfo.Hash) (Torrent, bool)
		// Close should shut down the client and release its resources.
		Close() error
	}

	// The Torrent interface describes the operations Engine performs on an
	// individual torrent in the client.
	Torrent interface {
		// GotInfo should return a channel that closes once the torrent's
		// metainfo has been received.
		GotInfo() events.Done
		// VerifyDataContext should re-hash every piece against the
		// on-disk data and update completion state accordingly.
		VerifyDataContext(ctx context.Context) error
		// DownloadAll should start downloading every file in the torrent.
		DownloadAll()
		// Drop should remove the torrent from the client.
		Drop()
		// InfoHash should return the torrent's info hash.
		InfoHash() metainfo.Hash
		// Name should return the torrent's display name.
		Name() string
		// Length should return the total length of the torrent's content.
		Length() int64
		// BytesCompleted should return how many bytes of the content have been downloaded.
		BytesCompleted() int64
		// Stats should return live peer / transfer statistics.
		Stats() anacrolix.TorrentStats
	}

	anacrolixClient struct {
		inner *anacrolix.Client
	}

	// The debugHandler type is a slog.Handler that passes every record to
	// the inner handler at debug level.
	debugHandler struct {
		inner slog.Handler
	}
)

// NewClient returns a Client backed by anacrolix/torrent, writing downloaded
// content under dataDir. The caller owns the returned Client's lifecycle and
// must Close it when no longer needed.
//
// The supplied PieceCompletion is used to persist piece state across the
// drop-and-re-add pause/resume cycle and across server restarts. The caller
// owns its lifecycle.
//
// Every line anacrolix/torrent emits goes to the supplied logger at debug
// level, regardless of the level anacrolix chose. At the default info level
// anacrolix stays quiet. Set the level to debug to see its output.
func NewClient(logger *slog.Logger, dataDir string, completion storage.PieceCompletion) (Client, error) {
	if dataDir == "" {
		return nil, errors.New("data directory is required")
	}
	if completion == nil {
		return nil, errors.New("piece completion store is required")
	}

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}

	cfg := anacrolix.NewDefaultClientConfig()
	cfg.DataDir = dataDir
	cfg.DefaultStorage = storage.NewFileWithCompletion(dataDir, completion)
	cfg.Slogger = slog.New(debugHandler{inner: logger.With("component", "anacrolix").Handler()})
	// Webseeds stay off by choice until we test them with this client.
	// Upstream fixed the 1.61.0 webseed panic on a dropped torrent in
	// 1.63.0 (anacrolix/torrent#1112).
	cfg.DisableWebseeds = true

	inner, err := anacrolix.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create torrent client: %w", err)
	}

	return &anacrolixClient{inner: inner}, nil
}

func (a *anacrolixClient) AddMagnet(uri string) (Torrent, error) {
	t, err := a.inner.AddMagnet(uri)
	if err != nil {
		return nil, err
	}

	return t, nil
}

func (a *anacrolixClient) AddTorrent(mi *metainfo.MetaInfo) (Torrent, error) {
	t, err := a.inner.AddTorrent(mi)
	if err != nil {
		return nil, err
	}

	return t, nil
}

func (a *anacrolixClient) Torrent(hash metainfo.Hash) (Torrent, bool) {
	t, ok := a.inner.Torrent(hash)
	if !ok {
		return nil, false
	}

	return t, true
}

func (a *anacrolixClient) Close() error {
	if errs := a.inner.Close(); len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}

func (h debugHandler) Enabled(ctx context.Context, _ slog.Level) bool {
	return h.inner.Enabled(ctx, slog.LevelDebug)
}

func (h debugHandler) Handle(ctx context.Context, record slog.Record) error {
	record.Level = slog.LevelDebug
	return h.inner.Handle(ctx, record)
}

func (h debugHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return debugHandler{inner: h.inner.WithAttrs(attrs)}
}

func (h debugHandler) WithGroup(name string) slog.Handler {
	return debugHandler{inner: h.inner.WithGroup(name)}
}
