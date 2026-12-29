package collector

import (
	"context"
	"github.com/volcengine/ve-tos-golang-sdk/v2/tos"
	"time"
)

// TOS has a separate storage endpoint and signing protocol.
func (w Worker) tosBuckets(options ...tos.ClientOption) (M, error) {
	if w.Provider != "volcengine" || !region.MatchString(w.Region) || w.Access == "" || w.Secret == "" {
		return nil, invalid("对象存储参数无效")
	}
	creds := tos.NewStaticCredentials(w.Access, w.Secret)
	creds.WithSecurityToken(w.Token)
	opts := []tos.ClientOption{tos.WithCredentials(creds), tos.WithRegion(w.Region), tos.WithMaxRetryCount(2), tos.WithFollowRedirectTimes(0)}
	c, e := tos.NewClientV2("https://tos-"+w.Region+".volces.com", append(opts, options...)...)
	if e != nil {
		return nil, invalid("对象存储客户端初始化失败")
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, e := c.ListBuckets(ctx, &tos.ListBucketsInput{})
	if e != nil {
		switch tos.StatusCode(e) {
		case 401, 403:
			return nil, invalid("认证或授权失败")
		case 429:
			return nil, invalid("接口限流，重试已耗尽")
		}
		return nil, invalid("TOS 清单查询失败")
	}
	if out.Buckets == nil {
		return nil, invalid("TOS 响应缺少 Buckets")
	}
	buckets := make([]any, 0, len(out.Buckets))
	for _, b := range out.Buckets {
		buckets = append(buckets, M{"Name": b.Name, "Location": b.Location, "CreationDate": b.CreationDate, "ProjectName": b.ProjectName, "BucketType": string(b.BucketType), "ExtranetEndpoint": b.ExtranetEndpoint, "IntranetEndpoint": b.IntranetEndpoint})
	}
	return M{"Buckets": buckets}, nil
}
