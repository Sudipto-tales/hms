package files_test

import (
	"context"
	"strings"
	"testing"

	"hms/internal/config"
	"hms/internal/files"
	"hms/internal/testenv"
)

func live() config.Config {
	return config.Config{Env: "production", S3Bucket: "hms-files", S3Region: "ap-south-1", S3Key: "k", S3Secret: "s"}
}

func TestLiveLinksPointAtMumbai(t *testing.T) {
	_, deps := testenv.Open(t)
	s, err := files.Open(live(), deps.Redis)
	if err != nil {
		t.Fatal(err)
	}
	key := "tenant/x/theme/" + t.Name() + ".png"
	deps.Redis.Del(context.Background(), "files:link:"+key)
	link, err := s.Link(context.Background(), key)
	if err != nil || !strings.HasPrefix(link, "https://hms-files.s3.ap-south-1.amazonaws.com/tenant/x/") || !strings.Contains(link, "X-Amz-Expires=3600") {
		t.Fatal(link, err)
	}
}

func TestRefusesToStartWithoutItsSettings(t *testing.T) {
	for name, change := range map[string]func(*config.Config){
		"bucket":         func(c *config.Config) { c.S3Bucket = "" },
		"key":            func(c *config.Config) { c.S3Key = "" },
		"secret":         func(c *config.Config) { c.S3Secret = "" },
		"local endpoint": func(c *config.Config) { c.S3Endpoint = "http://files:9000" },
	} {
		c := live()
		change(&c)
		if _, err := files.Open(c, nil); err == nil {
			t.Error("opens with a bad", name)
		}
	}
}

func TestRegionIsMumbaiUnlessSaid(t *testing.T) {
	t.Setenv("S3_REGION", "")
	if r := config.Load().S3Region; r != "ap-south-1" {
		t.Error(r)
	}
}
