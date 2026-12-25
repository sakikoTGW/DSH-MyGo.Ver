package app

// Original-byte sources shared by file actions and native drag preparation.
// Browser object URLs are meaningful only to their owning producer: a blob URL
// is never converted to a path or fetched by the process HTTP client.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const fileSourceImageLimit int64 = 64 * 1024 * 1024

var errFileBlobUnavailable = errors.New("blob source requires its owning byte provider")

type fileSourceBytes struct {
	Bytes     []byte
	MediaType string
	Name      string
}

// A resource resolver must authorize the private address through the owning
// Host and return its recorded identity. The address itself is never a path.
type fileAuthorizedResource struct {
	Path   string
	Size   int64
	SHA256 string
}

type fileSourcePolicy struct {
	Transport       http.RoundTripper
	HostURL         string
	ImageTimeout    time.Duration
	ImageMaxBytes   int64
	Blob            func(context.Context, string) (fileSourceBytes, error)
	ReadResource    func(context.Context, string) (fileSourceBytes, error)
	ResolveResource func(context.Context, string) (fileAuthorizedResource, error)
}

type fileSourceStream struct {
	io.ReadCloser
	MediaType string
	Name      string
}

func fileActionURL(source fileActionSource) string {
	if source.URL != "" {
		return source.URL
	}
	// Existing surfaces may already carry a remote URL in Path. Do not resolve
	// one against the workspace, including unsupported URL protocols.
	if strings.Contains(source.Path, "://") || strings.HasPrefix(source.Path, "data:") || strings.HasPrefix(source.Path, "blob:") {
		return source.Path
	}
	return ""
}

func fileActionResourceAddress(source fileActionSource) string {
	if source.ResourceAddress != "" {
		return source.ResourceAddress
	}
	if raw := fileActionURL(source); strings.HasPrefix(raw, "dsh-resource://") {
		return raw
	}
	return ""
}

func fileActionHasOriginal(source fileActionSource) bool {
	return fileActionURL(source) != "" || source.Bytes != nil || source.ResourceAddress != ""
}

// Resource bytes come only from the registered producer; an address is never
// interpreted as a local path. Resolve once so naming and saved bytes agree.
func (p fileSourcePolicy) materializeResource(ctx context.Context, source fileActionSource) (fileActionSource, error) {
	address := fileActionResourceAddress(source)
	if address == "" || source.Bytes != nil {
		return source, nil
	}
	if p.ReadResource == nil {
		return source, errors.New("authorized file resource provider unavailable")
	}
	resource, err := p.ReadResource(ctx, address)
	if err != nil {
		return source, err
	}
	if source.Name != "" && source.Name != resource.Name {
		return source, errors.New("resource name mismatch")
	}
	if source.Size != nil && *source.Size != int64(len(resource.Bytes)) {
		return source, errors.New("resource size mismatch")
	}
	if source.SHA256 != "" {
		digest := sha256.Sum256(resource.Bytes)
		if source.SHA256 != hex.EncodeToString(digest[:]) {
			return source, errors.New("resource hash mismatch")
		}
	}
	source.Name, source.Bytes, source.MediaType = resource.Name, resource.Bytes, resource.MediaType
	return source, ctx.Err()
}

func fileActionSourceName(source fileActionSource) string {
	name := source.Name
	if name == "" && fileActionURL(source) != "" {
		if u, err := url.Parse(fileActionURL(source)); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			name = filepath.Base(u.Path)
		}
	}
	if name == "" {
		name = fileActionName(source.Path)
	}
	if strings.Contains(name, "://") || strings.HasPrefix(name, "data:") || strings.HasPrefix(name, "blob:") {
		name = ""
	}
	if source.OutputExtension != "" {
		extension := strings.TrimPrefix(source.OutputExtension, ".")
		if extension != "" {
			name = strings.TrimSuffix(name, filepath.Ext(name)) + "." + extension
		}
	} else if filepath.Ext(name) == "" {
		mediaType, _, _ := mime.ParseMediaType(source.MediaType)
		extensions := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/svg+xml": ".svg", "application/pdf": ".pdf", "text/plain": ".txt"}
		if name == "" {
			name = "file"
		}
		name += extensions[mediaType]
	}
	return fileActionExportName(name)
}

func fileSourceCheckedHTTP(raw, application string, image bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("unsupported file source")
	}
	if image && application != "" {
		host, err := url.Parse(application)
		if err != nil || host.Hostname() == "" {
			return nil, errors.New("invalid application Host URL")
		}
		hostname := strings.ToLower(u.Hostname())
		if u.Port() == host.Port() && (strings.EqualFold(hostname, host.Hostname()) || hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1") {
			return nil, errors.New("application Host is not an image source")
		}
	}
	u.Fragment = ""
	return u, nil
}

func (p fileSourcePolicy) openHTTP(ctx context.Context, raw string, image bool) (fileSourceStream, error) {
	u, err := fileSourceCheckedHTTP(raw, p.HostURL, image)
	if err != nil {
		return fileSourceStream{}, err
	}
	transport := p.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	// No cookie jar, automatic redirect, Authorization or Referer inheritance.
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for redirects := 0; ; redirects++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return fileSourceStream{}, err
		}
		response, err := client.Do(request)
		if err != nil {
			return fileSourceStream{}, err
		}
		switch response.StatusCode {
		case 301, 302, 303, 307, 308:
			response.Body.Close()
			location, err := response.Location()
			if err != nil || redirects >= 20 {
				return fileSourceStream{}, errors.New("invalid file redirect")
			}
			u, err = fileSourceCheckedHTTP(location.String(), p.HostURL, image)
			if err != nil {
				return fileSourceStream{}, err
			}
			continue
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			response.Body.Close()
			return fileSourceStream{}, fmt.Errorf("original file unavailable (%d)", response.StatusCode)
		}
		name := filepath.Base(u.Path)
		if _, parameters, err := mime.ParseMediaType(response.Header.Get("Content-Disposition")); err == nil && parameters["filename"] != "" {
			name = parameters["filename"]
		}
		return fileSourceStream{ReadCloser: response.Body, MediaType: response.Header.Get("Content-Type"), Name: name}, nil
	}
}

func fileSourceDataURL(raw string) (fileSourceStream, error) {
	// URL fragments are not part of fetch(data:) bytes; an encoded %23 is.
	raw, _, _ = strings.Cut(raw, "#")
	body, ok := strings.CutPrefix(raw, "data:")
	if !ok {
		return fileSourceStream{}, errors.New("invalid data source")
	}
	header, encoded, ok := strings.Cut(body, ",")
	if !ok {
		return fileSourceStream{}, errors.New("invalid data source")
	}
	encoded, err := url.PathUnescape(encoded)
	if err != nil {
		return fileSourceStream{}, err
	}
	mediaType := strings.TrimSuffix(header, ";base64")
	if mediaType == "" {
		mediaType = "text/plain;charset=US-ASCII"
	}
	var reader io.Reader = strings.NewReader(encoded)
	if strings.HasSuffix(header, ";base64") {
		reader = base64.NewDecoder(base64.StdEncoding, reader)
	}
	return fileSourceStream{ReadCloser: io.NopCloser(reader), MediaType: mediaType}, nil
}

func (p fileSourcePolicy) open(ctx context.Context, source fileActionSource) (fileSourceStream, error) {
	if err := ctx.Err(); err != nil {
		return fileSourceStream{}, err
	}
	if fileActionResourceAddress(source) != "" && source.Bytes == nil {
		resolved, err := p.materializeResource(ctx, source)
		if err != nil {
			return fileSourceStream{}, err
		}
		source = resolved
	}
	if source.Bytes != nil {
		return fileSourceStream{ReadCloser: io.NopCloser(bytes.NewReader(source.Bytes)), MediaType: source.MediaType, Name: source.Name}, nil
	}
	raw := fileActionURL(source)
	if strings.HasPrefix(raw, "blob:") {
		resolver := source.Blob
		if resolver == nil {
			resolver = p.Blob
		}
		if resolver == nil {
			return fileSourceStream{}, errFileBlobUnavailable
		}
		result, err := resolver(ctx, raw)
		if err != nil {
			return fileSourceStream{}, err
		}
		if err := ctx.Err(); err != nil {
			return fileSourceStream{}, err
		}
		return fileSourceStream{ReadCloser: io.NopCloser(bytes.NewReader(result.Bytes)), MediaType: result.MediaType}, nil
	}
	if strings.HasPrefix(raw, "data:") {
		return fileSourceDataURL(raw)
	}
	if raw != "" {
		return p.openHTTP(ctx, raw, false)
	}
	return fileSourceStream{}, errors.New("source is not an original-byte URL")
}

type fileSourceContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r fileSourceContextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

// readClipboardImage returns the unmodified source bytes; clipboard pixel
// conversion remains a separate operation after this bounded read.
func (p fileSourcePolicy) readClipboardImage(ctx context.Context, raw string) (fileSourceBytes, error) {
	timeout := p.ImageTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	limit := p.ImageMaxBytes
	if limit <= 0 {
		limit = fileSourceImageLimit
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stream, err := p.openHTTP(ctx, raw, true)
	if err != nil {
		return fileSourceBytes{}, err
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(fileSourceContextReader{ctx, stream}, limit+1))
	if err != nil {
		return fileSourceBytes{}, err
	}
	if int64(len(data)) > limit {
		return fileSourceBytes{}, errors.New("original image exceeds the download limit")
	}
	if err := ctx.Err(); err != nil {
		return fileSourceBytes{}, err
	}
	return fileSourceBytes{Bytes: data, MediaType: stream.MediaType}, nil
}

// writeOriginal streams directly to an exclusively-created output. Callers own
// destination policy and remove failed/partial outputs before returning.
func (p fileSourcePolicy) writeOriginal(ctx context.Context, source fileActionSource, destination io.Writer) error {
	stream, err := p.open(ctx, source)
	if err != nil {
		return err
	}
	_, err = io.Copy(destination, fileSourceContextReader{ctx, stream})
	err = errors.Join(err, stream.Close())
	if err == nil {
		err = ctx.Err()
	}
	return err
}

func fileSourceDownload(ctx context.Context, p fileSourcePolicy, source fileActionSource, directory string) (string, error) {
	var err error
	source, err = p.materializeResource(ctx, source)
	if err != nil {
		return "", err
	}
	if directory == "" {
		return "", os.ErrNotExist
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	name := fileActionSourceName(source)
	extension := filepath.Ext(name)
	stem := strings.TrimSuffix(name, extension)
	for index := 0; ; index++ {
		candidate := name
		if index > 0 {
			suffix := fmt.Sprintf(" (%d)", index)
			candidate = fileActionTruncateBytes(stem, 255-len(extension)-len(suffix)) + suffix + extension
		}
		path := filepath.Join(directory, candidate)
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			if _, statErr := os.Lstat(path); statErr == nil {
				continue
			}
			return "", err
		}
		err = p.writeOriginal(ctx, source, out)
		err = errors.Join(err, out.Close())
		if err != nil {
			return "", errors.Join(err, os.Remove(path))
		}
		return path, nil
	}
}

func fileSourceSaveAs(ctx context.Context, p fileSourcePolicy, source fileActionSource, destination string) error {
	out, err := os.CreateTemp(filepath.Dir(destination), ".dsh-original-*")
	if err != nil {
		return err
	}
	temporary := out.Name()
	defer os.Remove(temporary)
	err = p.writeOriginal(ctx, source, out)
	if err == nil {
		err = out.Sync()
	}
	err = errors.Join(err, out.Close())
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return replaceOfficialShortcutFile(temporary, destination)
}
