package library

import (
	"encoding/json"
	"math/rand"
	"os"
	"sort"
	"time"
)

// PlayEvent 记录本机播放，只用于本地推荐。
type PlayEvent struct {
	Path string `json:"path"`
	At   int64  `json:"at"`
}

func LoadHistory(path string) []PlayEvent {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var events []PlayEvent
	if json.Unmarshal(data, &events) != nil {
		return nil
	}
	return events
}

func SaveHistory(path string, events []PlayEvent) error {
	if path == "" {
		return os.ErrNotExist
	}
	if err := os.MkdirAll(filepathDir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func filepathDir(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[:i]
		}
	}
	return "."
}

// RememberPlay 追加一次播放并丢掉过旧的记录。
func RememberPlay(events []PlayEvent, path string, at time.Time, limit int) []PlayEvent {
	path = cleanStoredPath(path)
	if path == "" {
		return events
	}
	if limit <= 0 {
		limit = 500
	}
	events = append(events, PlayEvent{Path: path, At: at.Unix()})
	if len(events) > limit {
		events = append([]PlayEvent(nil), events[len(events)-limit:]...)
	}
	return events
}

func cleanStoredPath(path string) string {
	return pathKey(path)
}

// Daily 只用本地曲库和播放记录生成一天内稳定的推荐。
func Daily(tracks []Track, history []PlayEvent, now time.Time, limit int) []Track {
	if limit <= 0 {
		limit = 20
	}
	if len(tracks) == 0 {
		return []Track{}
	}
	seed := int64(now.Year()*10000 + int(now.Month())*100 + now.Day())
	rng := rand.New(rand.NewSource(seed))
	recentCutoff := now.Add(-14 * 24 * time.Hour).Unix()
	played := map[string]int64{}
	for _, event := range history {
		key := pathKey(event.Path)
		if event.At > played[key] {
			played[key] = event.At
		}
	}
	byRecent := append([]Track(nil), tracks...)
	sort.Slice(byRecent, func(i, j int) bool { return byRecent[i].ModTime > byRecent[j].ModTime })
	var fresh []Track
	for _, track := range tracks {
		if played[pathKey(track.Path)] < recentCutoff {
			fresh = append(fresh, track)
		}
	}
	shuffleTracks(rng, fresh)
	variety := varietyPick(tracks, rng, limit)
	var picked []Track
	seen := map[string]bool{}
	take := func(list []Track, n int) {
		for _, track := range list {
			if len(picked) >= limit || n <= 0 {
				return
			}
			key := pathKey(track.Path)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			picked = append(picked, track)
			n--
		}
	}
	each := limit / 3
	if each < 1 {
		each = 1
	}
	take(byRecent, each)
	take(fresh, each)
	take(variety, limit)
	if len(picked) < limit && len(picked) < len(tracks) {
		rest := append([]Track(nil), tracks...)
		shuffleTracks(rng, rest)
		take(rest, limit)
	}
	return picked
}

func varietyPick(tracks []Track, rng *rand.Rand, limit int) []Track {
	buckets := map[string][]Track{}
	var keys []string
	for _, track := range tracks {
		key := track.Album
		if key == "" {
			key = track.Artist
		}
		if key == "" {
			key = track.Path
		}
		if _, ok := buckets[key]; !ok {
			keys = append(keys, key)
		}
		buckets[key] = append(buckets[key], track)
	}
	sort.Strings(keys)
	shuffleStrings(rng, keys)
	var out []Track
	for len(out) < limit {
		progress := false
		for _, key := range keys {
			list := buckets[key]
			if len(list) == 0 {
				continue
			}
			out = append(out, list[0])
			buckets[key] = list[1:]
			progress = true
			if len(out) >= limit {
				break
			}
		}
		if !progress {
			break
		}
	}
	return out
}

func shuffleTracks(rng *rand.Rand, tracks []Track) {
	rng.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
}

func shuffleStrings(rng *rand.Rand, values []string) {
	rng.Shuffle(len(values), func(i, j int) { values[i], values[j] = values[j], values[i] })
}
