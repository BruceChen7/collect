package youtube

import (
	"strings"
	"time"

	"collect/internal/model"
)

const LikedTitle = "点赞视频"

type ListRef struct {
	PlaylistID string
	Title      string
	Liked      bool
}

type FetchedList struct {
	Ref   ListRef
	Items []PlaylistItem
}

func WatchURL(videoID string) string {
	return "https://www.youtube.com/watch?v=" + videoID
}

func MapItems(lists []FetchedList, now time.Time) []model.Item {
	var out []model.Item
	pos := make(map[string]int)
	for _, l := range lists {
		liked := l.Ref.Liked
		name := strings.TrimSpace(l.Ref.Title)
		if name == "" && liked {
			name = LikedTitle
		}
		if name == "" {
			name = strings.TrimSpace(l.Ref.PlaylistID)
		}
		for _, pi := range l.Items {
			id := strings.TrimSpace(pi.VideoID)
			if id == "" {
				continue
			}
			if idx, ok := pos[id]; ok {
				it := &out[idx]
				if it.Container == LikedTitle && !liked && name != "" && name != LikedTitle {
					it.Container = name
				}
				if name != "" && !hasString(it.Tags, name) {
					it.Tags = append(it.Tags, name)
				}
				if !pi.AddedAt.IsZero() && (it.SavedAt.IsZero() || pi.AddedAt.Before(it.SavedAt)) {
					it.SavedAt = pi.AddedAt
				}
				continue
			}
			it := model.Item{
				Source:     model.SourceYouTube,
				ExternalID: id,
				Kind:       model.KindVideo,
				Title:      strings.TrimSpace(pi.Title),
				Body:       strings.TrimSpace(pi.Description),
				URL:        WatchURL(id),
				Author:     strings.TrimSpace(pi.ChannelTitle),
				Container:  name,
				Unread:     true,
				SavedAt:    pi.AddedAt,
				SyncedAt:   now,
				Raw:        pi.Raw,
			}
			if it.Title == "" {
				it.Title = it.URL
			}
			if it.SavedAt.IsZero() {
				it.SavedAt = pi.VideoPublishedAt
			}
			if strings.TrimSpace(pi.Thumbnail.URL) != "" {
				it.Media = []model.Media{{
					URL:    strings.TrimSpace(pi.Thumbnail.URL),
					Width:  pi.Thumbnail.Width,
					Height: pi.Thumbnail.Height,
				}}
			}
			if name != "" {
				it.Tags = []string{name}
			}
			pos[id] = len(out)
			out = append(out, it)
		}
	}
	return out
}

func hasString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
