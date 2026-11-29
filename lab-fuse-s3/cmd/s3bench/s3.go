package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type s3Client struct {
	endpoint, bucket, region, key, secret string
	http                                  *http.Client
}

func hash(p []byte) string { sum := sha256.Sum256(p); return hex.EncodeToString(sum[:]) }
func mac(key []byte, s string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(s))
	return h.Sum(nil)
}

func (s s3Client) request(method, key string, q url.Values, data []byte, rng string) (*http.Response, error) {
	u, err := url.Parse(strings.TrimRight(s.endpoint, "/") + "/" + s.bucket)
	if err != nil {
		return nil, err
	}
	if key != "" {
		u.Path += "/" + key
	}
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	req, err := http.NewRequest(method, u.String(), bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	date := now.Format("20060102")
	stamp := now.Format("20060102T150405Z")
	payload := hash(data)
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", payload)
	names := "host;x-amz-content-sha256;x-amz-date"
	headers := "host:" + u.Host + "\nx-amz-content-sha256:" + payload + "\nx-amz-date:" + stamp + "\n"
	canonical := strings.Join([]string{method, u.EscapedPath(), u.RawQuery, headers, names, payload}, "\n")
	scope := date + "/" + s.region + "/s3/aws4_request"
	msg := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hash([]byte(canonical))
	signKey := mac(mac(mac(mac([]byte("AWS4"+s.secret), date), s.region), "s3"), "aws4_request")
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.key+"/"+scope+", SignedHeaders="+names+", Signature="+hex.EncodeToString(mac(signKey, msg)))
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("S3 %s %s: HTTP %d: %s", method, key, resp.StatusCode, b)
	}
	if rng != "" && resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		return nil, fmt.Errorf("Range returned %d", resp.StatusCode)
	}
	return resp, nil
}

func (s s3Client) put(k string, p []byte) error {
	resp, e := s.request("PUT", k, nil, p, "")
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	_, e = io.Copy(io.Discard, resp.Body)
	return e
}
func (s s3Client) read(k string, offset, n int64) error {
	rng := ""
	if offset >= 0 {
		rng = fmt.Sprintf("bytes=%d-%d", offset, offset+n-1)
	}
	resp, e := s.request("GET", k, nil, nil, rng)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	actual, e := io.Copy(io.Discard, resp.Body)
	if e == nil && actual != n {
		e = fmt.Errorf("expected %d bytes, read %d", n, actual)
	}
	return e
}
func (s s3Client) list(prefix string) (int, error) {
	q := url.Values{"list-type": {"2"}, "prefix": {prefix}}
	count := 0
	for {
		resp, e := s.request("GET", "", q, nil, "")
		if e != nil {
			return count, e
		}
		var page struct {
			Items []struct{ Key string } `xml:"Contents"`
			More  bool                   `xml:"IsTruncated"`
			Token string                 `xml:"NextContinuationToken"`
		}
		e = xml.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if e != nil {
			return count, e
		}
		for _, item := range page.Items {
			if strings.HasSuffix(item.Key, "/") {
				continue
			}
			count++
		}
		if !page.More {
			return count, nil
		}
		if page.Token == "" || page.Token == q.Get("continuation-token") {
			return count, fmt.Errorf("invalid ListObjectsV2 token")
		}
		q.Set("continuation-token", page.Token)
	}
}

func (s s3Client) verify(key string, expected []byte) error {
	resp, e := s.request("GET", key, nil, nil, "")
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	h := sha256.New()
	n, e := io.Copy(h, resp.Body)
	if e != nil {
		return e
	}
	if n != int64(len(expected)) || hex.EncodeToString(h.Sum(nil)) != hash(expected) {
		return fmt.Errorf("size or SHA-256 differs for %s", key)
	}
	return nil
}
