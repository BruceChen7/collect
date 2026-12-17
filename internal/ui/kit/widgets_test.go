package kit

import (
	"testing"

	"collect/internal/model"
)

func TestRowMeta(t *testing.T) {
	cases := []struct {
		name string
		item model.Item
		want string
	}{
		{
			name: "url domain wins",
			item: model.Item{Kind: model.KindArticle, URL: "https://www.example.com/a"},
			want: "example.com",
		},
		{
			name: "image with dimensions",
			item: model.Item{Kind: model.KindImage, Media: []model.Media{{MIME: "image/jpeg", Width: 4032, Height: 3024}}},
			want: "图片 · 4032×3024",
		},
		{
			name: "pdf file",
			item: model.Item{Kind: model.KindFile, Media: []model.Media{{MIME: "application/pdf"}}},
			want: "PDF",
		},
		{
			name: "video with dimensions",
			item: model.Item{Kind: model.KindVideo, Media: []model.Media{{MIME: "video/mp4", Width: 1280, Height: 720}}},
			want: "视频 · 1280×720",
		},
		{
			name: "link without url",
			item: model.Item{Kind: model.KindLink},
			want: "链接",
		},
		{
			name: "text without media",
			item: model.Item{Kind: model.KindText},
			want: "消息",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RowMeta(tc.item); got != tc.want {
				t.Fatalf("RowMeta = %q, want %q", got, tc.want)
			}
		})
	}
}
