package storage

import "strings"

// bucketSegment returns bucketID percent-encoded as the one path segment a bucket occupies in a
// route, failing with [ErrMissingBucketID] when it is empty and [ErrDotSegment] when it is "." or
// "..".
func bucketSegment(bucketID string) (string, error) {
	switch bucketID {
	case "":
		return "", ErrMissingBucketID
	case ".", "..":
		return "", ErrDotSegment
	}
	return encodeSegment(bucketID), nil
}

// upperHexDigits indexes the digits of percent-escapes.
const upperHexDigits = "0123456789ABCDEF"

// encodeSegment percent-encodes one path segment byte by byte over its UTF-8 encoding. Every byte
// other than an RFC 3986 unreserved character (a letter, a digit, "-", ".", "_" or "~") becomes "%"
// followed by two uppercase hexadecimal digits. A "%" in the segment is encoded as "%25", never
// read as the start of an escape, so the text percent-decodes back to exactly what the caller
// passed.
func encodeSegment(segment string) string {
	var encoded strings.Builder
	encoded.Grow(len(segment))
	for _, octet := range []byte(segment) {
		if unreserved(octet) {
			encoded.WriteByte(octet)
			continue
		}
		encoded.WriteByte('%')
		encoded.WriteByte(upperHexDigits[octet>>4])
		encoded.WriteByte(upperHexDigits[octet&0x0F])
	}
	return encoded.String()
}

// unreserved reports whether octet is an RFC 3986 unreserved character.
func unreserved(octet byte) bool {
	return 'a' <= octet && octet <= 'z' || 'A' <= octet && octet <= 'Z' || '0' <= octet && octet <= '9' ||
		octet == '-' || octet == '.' || octet == '_' || octet == '~'
}

// objectPath returns the path of the file at key in bucketID, percent-encoded segment by segment.
// The bucket id is one segment, and key is split at every "/" with each part one segment, so that a
// "/" in key separates segments and nothing else does. An empty segment, from a leading, trailing
// or doubled "/" or from an empty key, is kept. It fails with [ErrMissingBucketID] when bucketID is
// empty and [ErrDotSegment] when bucketID or a segment of key is "." or "..".
func objectPath(bucketID, key string) (string, error) {
	bucket, err := bucketSegment(bucketID)
	if err != nil {
		return "", err
	}
	segments := strings.Split(key, "/")
	for i, segment := range segments {
		if segment == "." || segment == ".." {
			return "", ErrDotSegment
		}
		segments[i] = encodeSegment(segment)
	}
	return bucket + "/" + strings.Join(segments, "/"), nil
}
