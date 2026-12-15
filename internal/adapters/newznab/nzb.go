package newznab

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/text/encoding/charmap"

	"github.com/media-manager/media-manager/internal/indexers"
)

func (client *Client) GetNZBPackageFromLocatorGuarded(ctx context.Context, nativeID, locatorReference string, guard func(context.Context) error) (NZBPackage, error) {
	var identity [sha256.Size]byte
	validate := func(body []byte) (indexers.Outcome, error) {
		if provider, ok := providerErrorDocument(body); ok {
			return validationFailureOutcome(provider), provider
		}
		parsed, parseErr := PackageIdentity(body)
		if parseErr != nil {
			return indexers.OutcomeSystemFailure, classified("newznab_invalid_nzb", ErrInvalidNZB)
		}
		identity = parsed
		return indexers.OutcomeSuccess, nil
	}
	target, advertised, err := advertisedDownloadTarget(locatorReference, nativeID, client.config.BaseURL, client.config.APIKey)
	if err != nil {
		return NZBPackage{}, classified("newznab_download_locator_rejected", errors.New("advertised Newznab download locator was rejected"))
	}
	if !advertised {
		// Providers with a verified release-ID contract are fetched directly;
		// every other provider keeps the standard t=get path.
		target, advertised, err = releaseIDDownloadTarget(nativeID, client.config.BaseURL, client.config.APIKey)
		if err != nil {
			return NZBPackage{}, classified("newznab_download_locator_rejected", errors.New("verified Newznab download target was rejected"))
		}
	}
	var body []byte
	if advertised {
		body, err = client.requestTargetGuarded(ctx, indexers.WorkloadRetrieval, target, client.nzbLimit, guard, true, validate)
	} else {
		body, err = client.requestGuarded(ctx, indexers.WorkloadRetrieval, []Param{{Name: "t", Value: "get"}, {Name: "id", Value: nativeID}}, client.nzbLimit, guard, true, validate)
	}
	if err != nil {
		return NZBPackage{}, err
	}
	return NZBPackage{Body: body, Identity: identity}, nil
}

func PackageIdentity(body []byte) ([sha256.Size]byte, error) {
	var zero [sha256.Size]byte
	decoder := xml.NewDecoder(bytes.NewReader(body))
	decoder.Strict = true
	decoder.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(strings.TrimSpace(charset)) {
		case "iso-8859-1", "iso8859-1", "latin1", "latin-1":
			return charmap.ISO8859_1.NewDecoder().Reader(input), nil
		case "utf-8", "utf8", "us-ascii", "ascii":
			return input, nil
		default:
			return nil, fmt.Errorf("unsupported NZB XML encoding %q", charset)
		}
	}
	identity := sha256.New()
	_, _ = identity.Write([]byte("media-manager-nzb-package-v1\x00"))
	rootSeen, rootClosed := false, false
	depth, files, segments, tokens := 0, 0, 0, 0
	fileDepth, fileSegments := 0, 0
	segmentDepth := 0
	segmentBytes, segmentNumber := uint64(0), uint64(0)
	var messageID strings.Builder
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return zero, err
		}
		tokens++
		if tokens > 4_000_000 {
			return zero, ErrInvalidNZB
		}
		switch typed := token.(type) {
		case xml.StartElement:
			if !rootSeen {
				if !strings.EqualFold(typed.Name.Local, "nzb") {
					return zero, ErrInvalidNZB
				}
				rootSeen = true
			} else if rootClosed {
				return zero, ErrInvalidNZB
			}
			if segmentDepth != 0 {
				return zero, ErrInvalidNZB
			}
			depth++
			if strings.EqualFold(typed.Name.Local, "file") {
				if fileDepth != 0 {
					return zero, ErrInvalidNZB
				}
				files++
				if files > maxNZBFiles {
					return zero, ErrInvalidNZB
				}
				fileDepth, fileSegments = depth, 0
				_, _ = identity.Write([]byte{0xf0})
			}
			if strings.EqualFold(typed.Name.Local, "segment") {
				if fileDepth == 0 || depth <= fileDepth {
					return zero, ErrInvalidNZB
				}
				segments++
				fileSegments++
				if segments > maxNZBSegments {
					return zero, ErrInvalidNZB
				}
				var bytesText, numberText string
				for _, attribute := range typed.Attr {
					switch strings.ToLower(attribute.Name.Local) {
					case "bytes":
						bytesText = strings.TrimSpace(attribute.Value)
					case "number":
						numberText = strings.TrimSpace(attribute.Value)
					}
				}
				segmentBytes, err = strconv.ParseUint(bytesText, 10, 63)
				if err != nil || segmentBytes == 0 {
					return zero, ErrInvalidNZB
				}
				segmentNumber, err = strconv.ParseUint(numberText, 10, 31)
				if err != nil || segmentNumber == 0 {
					return zero, ErrInvalidNZB
				}
				segmentDepth = depth
				messageID.Reset()
			}
		case xml.CharData:
			if segmentDepth != 0 {
				if messageID.Len()+len(typed) > maxNZBMessageIDBytes {
					return zero, ErrInvalidNZB
				}
				_, _ = messageID.Write(typed)
			}
		case xml.EndElement:
			if segmentDepth == depth && strings.EqualFold(typed.Name.Local, "segment") {
				message := strings.TrimSpace(messageID.String())
				if message == "" {
					return zero, ErrInvalidNZB
				}
				_, _ = identity.Write([]byte{0x51})
				writeNZBIdentityUint(identity, segmentNumber)
				writeNZBIdentityUint(identity, segmentBytes)
				writeNZBIdentityUint(identity, uint64(len(message)))
				_, _ = io.WriteString(identity, message)
				segmentDepth = 0
			}
			if fileDepth == depth && strings.EqualFold(typed.Name.Local, "file") {
				if fileSegments == 0 || segmentDepth != 0 {
					return zero, ErrInvalidNZB
				}
				_, _ = identity.Write([]byte{0x0f})
				fileDepth = 0
			}
			depth--
			if depth < 0 {
				return zero, ErrInvalidNZB
			}
			if rootSeen && depth == 0 {
				rootClosed = true
			}
		}
	}
	if !rootSeen || !rootClosed || depth != 0 || fileDepth != 0 || segmentDepth != 0 || files == 0 || segments == 0 {
		return zero, ErrInvalidNZB
	}
	var result [sha256.Size]byte
	copy(result[:], identity.Sum(nil))
	return result, nil
}

func writeNZBIdentityUint(writer io.Writer, value uint64) {
	var encoded [binary.MaxVarintLen64]byte
	length := binary.PutUvarint(encoded[:], value)
	_, _ = writer.Write(encoded[:length])
}
