// Package oss issues temporary object storage credentials to DJI devices (storage_config_get).
package oss

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/google/uuid"

	"github.com/kunker002/dji-dock-mcp/internal/settings"
)

// Credentials matches the "credentials" object in storage_config_get replies.
type Credentials struct {
	AccessKeyID     string `json:"access_key_id"`
	AccessKeySecret string `json:"access_key_secret"`
	Expire          int64  `json:"expire"` // seconds of validity
	SecurityToken   string `json:"security_token"`
}

// StorageConfig is the output of storage_config_get.
type StorageConfig struct {
	Bucket          string      `json:"bucket"`
	Credentials     Credentials `json:"credentials"`
	Endpoint        string      `json:"endpoint"`
	ObjectKeyPrefix string      `json:"object_key_prefix"`
	Provider        string      `json:"provider"`
	Region          string      `json:"region"`
}

type Issuer struct {
	mu       sync.Mutex
	cached   *Credentials
	expires  time.Time
	cacheKey string
	client   *http.Client
}

func NewIssuer() *Issuer { return &Issuer{client: &http.Client{Timeout: 15 * time.Second}} }

// Invalidate drops cached credentials (call after settings change).
func (i *Issuer) Invalidate() {
	i.mu.Lock()
	i.cached = nil
	i.mu.Unlock()
}

// StorageConfig returns the config handed to devices.
func (i *Issuer) StorageConfig(ctx context.Context, c settings.OSS) (*StorageConfig, error) {
	cred, err := i.Credentials(ctx, c)
	if err != nil {
		return nil, err
	}
	return &StorageConfig{
		Bucket:          c.Bucket,
		Credentials:     *cred,
		Endpoint:        c.Endpoint,
		ObjectKeyPrefix: c.ObjectKeyPrefix,
		Provider:        c.Provider,
		Region:          c.Region,
	}, nil
}

func (i *Issuer) Credentials(ctx context.Context, c settings.OSS) (*Credentials, error) {
	if c.AccessKey == "" || c.SecretKey == "" {
		return nil, fmt.Errorf("OSS AccessKey/SecretKey 未配置")
	}
	expire := c.ExpireSec
	if expire < 900 {
		expire = 3600
	}
	key := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%d", c.Provider, c.CredentialMode, c.Endpoint, c.STSEndpoint, c.AccessKey, c.RoleArn, expire)
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.cached != nil && i.cacheKey == key && time.Until(i.expires) > 5*time.Minute {
		left := *i.cached
		left.Expire = int64(time.Until(i.expires).Seconds())
		return &left, nil
	}
	var cred *Credentials
	var err error
	switch {
	case c.CredentialMode == "static":
		cred = &Credentials{AccessKeyID: c.AccessKey, AccessKeySecret: c.SecretKey, Expire: int64(expire)}
	case c.Provider == "ali":
		cred, err = i.aliyunAssumeRole(ctx, c, expire)
	default:
		cred, err = s3AssumeRole(ctx, c, expire)
	}
	if err != nil {
		return nil, err
	}
	i.cached, i.cacheKey, i.expires = cred, key, time.Now().Add(time.Duration(cred.Expire)*time.Second)
	return cred, nil
}

// s3AssumeRole works for AWS STS and MinIO (MinIO exposes AssumeRole on the S3 endpoint).
func s3AssumeRole(ctx context.Context, c settings.OSS, expire int) (*Credentials, error) {
	endpoint := c.STSEndpoint
	if endpoint == "" && c.Provider == "minio" {
		endpoint = c.Endpoint
	}
	region := c.Region
	if region == "" {
		region = "us-east-1"
	}
	opts := sts.Options{
		Region:      region,
		Credentials: credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, ""),
	}
	if endpoint != "" {
		opts.BaseEndpoint = aws.String(endpoint)
	}
	cli := sts.New(opts)
	role := c.RoleArn
	if role == "" {
		role = "arn:aws:iam::000000000000:role/dji-dock" // MinIO ignores the role ARN
	}
	sess := c.RoleSessionName
	if sess == "" {
		sess = "dji-dock"
	}
	out, err := cli.AssumeRole(ctx, &sts.AssumeRoleInput{
		RoleArn:         aws.String(role),
		RoleSessionName: aws.String(sess),
		DurationSeconds: aws.Int32(int32(expire)),
	})
	if err != nil {
		return nil, fmt.Errorf("AssumeRole 失败: %w", err)
	}
	return &Credentials{
		AccessKeyID:     aws.ToString(out.Credentials.AccessKeyId),
		AccessKeySecret: aws.ToString(out.Credentials.SecretAccessKey),
		SecurityToken:   aws.ToString(out.Credentials.SessionToken),
		Expire:          int64(time.Until(aws.ToTime(out.Credentials.Expiration)).Seconds()),
	}, nil
}

func aliEscape(s string) string {
	s = url.QueryEscape(s)
	s = strings.ReplaceAll(s, "+", "%20")
	s = strings.ReplaceAll(s, "*", "%2A")
	return strings.ReplaceAll(s, "%7E", "~")
}

// aliyunAssumeRole calls Alibaba Cloud STS AssumeRole (RPC style, signature v1).
func (i *Issuer) aliyunAssumeRole(ctx context.Context, c settings.OSS, expire int) (*Credentials, error) {
	if c.RoleArn == "" {
		return nil, fmt.Errorf("阿里云 STS 需要配置 RoleArn (acs:ram::<uid>:role/<name>)")
	}
	endpoint := c.STSEndpoint
	if endpoint == "" {
		endpoint = "https://sts.aliyuncs.com"
	}
	if !strings.HasPrefix(endpoint, "http") {
		endpoint = "https://" + endpoint
	}
	sess := c.RoleSessionName
	if sess == "" {
		sess = "dji-dock"
	}
	params := map[string]string{
		"Action":           "AssumeRole",
		"Version":          "2015-04-01",
		"Format":           "JSON",
		"AccessKeyId":      c.AccessKey,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureVersion": "1.0",
		"SignatureNonce":   uuid.NewString(),
		"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"RoleArn":          c.RoleArn,
		"RoleSessionName":  sess,
		"DurationSeconds":  fmt.Sprint(expire),
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, aliEscape(k)+"="+aliEscape(params[k]))
	}
	canonical := strings.Join(parts, "&")
	toSign := "GET&" + aliEscape("/") + "&" + aliEscape(canonical)
	mac := hmac.New(sha1.New, []byte(c.SecretKey+"&"))
	mac.Write([]byte(toSign))
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	u := strings.TrimRight(endpoint, "/") + "/?" + canonical + "&Signature=" + aliEscape(sig)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := i.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("阿里云 STS 请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var r struct {
		Message     string `json:"Message"`
		Code        string `json:"Code"`
		Credentials struct {
			AccessKeyID     string `json:"AccessKeyId"`
			AccessKeySecret string `json:"AccessKeySecret"`
			SecurityToken   string `json:"SecurityToken"`
			Expiration      string `json:"Expiration"`
		} `json:"Credentials"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("阿里云 STS 返回无法解析 (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK || r.Credentials.AccessKeyID == "" {
		return nil, fmt.Errorf("阿里云 STS 错误: %s %s", r.Code, r.Message)
	}
	exp := int64(expire)
	if t, err := time.Parse(time.RFC3339, r.Credentials.Expiration); err == nil {
		exp = int64(time.Until(t).Seconds())
	}
	return &Credentials{
		AccessKeyID:     r.Credentials.AccessKeyID,
		AccessKeySecret: r.Credentials.AccessKeySecret,
		SecurityToken:   r.Credentials.SecurityToken,
		Expire:          exp,
	}, nil
}

// PublicURL returns a browser link to an uploaded object, if a public URL prefix is configured.
func PublicURL(c settings.OSS, objectKey string) string {
	if c.PublicURL == "" || objectKey == "" {
		return ""
	}
	return strings.TrimRight(c.PublicURL, "/") + "/" + strings.TrimLeft(objectKey, "/")
}
