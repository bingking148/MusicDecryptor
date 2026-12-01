package library

// Queue 是当前播放队列。它只记录曲目顺序和位置，不依赖界面。
type Queue struct {
	IDs   []string
	Index int
}

func newQueue() Queue {
	return Queue{Index: -1}
}

// Current 返回正在播放的曲目编号。
func (q Queue) Current() (string, bool) {
	if q.Index < 0 || q.Index >= len(q.IDs) {
		return "", false
	}
	return q.IDs[q.Index], true
}

func (q Queue) hasNext() bool { return q.Index >= 0 && q.Index+1 < len(q.IDs) }

func (q Queue) hasPrev() bool { return q.Index > 0 }

// Play 用给定顺序建立队列，并从 id 开始。id 不在列表中时队列保持原样。
func (q *Queue) Play(ids []string, id string) bool {
	if id == "" {
		return false
	}
	clean := make([]string, 0, len(ids))
	pos := map[string]int{}
	for _, item := range ids {
		if item == "" {
			continue
		}
		if _, ok := pos[item]; ok {
			continue
		}
		pos[item] = len(clean)
		clean = append(clean, item)
	}
	index, ok := pos[id]
	if !ok {
		return false
	}
	q.IDs = clean
	q.Index = index
	return true
}

// Next 移到下一首。已经是最后一首时停在原地。
func (q *Queue) Next() (string, bool) {
	if !q.hasNext() {
		return "", false
	}
	q.Index++
	return q.IDs[q.Index], true
}

// Prev 移到上一首。已经是第一首时停在原地。
func (q *Queue) Prev() (string, bool) {
	if !q.hasPrev() {
		return "", false
	}
	q.Index--
	return q.IDs[q.Index], true
}

// Retain 去掉已经不在曲库里的曲目。当前这首还在时，位置跟着它走。
func (q *Queue) Retain(valid func(string) bool) {
	if len(q.IDs) == 0 {
		q.Index = -1
		return
	}
	current, has := q.Current()
	next := make([]string, 0, len(q.IDs))
	newIndex := -1
	for _, id := range q.IDs {
		if valid != nil && !valid(id) {
			continue
		}
		if has && id == current {
			newIndex = len(next)
		}
		next = append(next, id)
	}
	q.IDs = next
	q.Index = newIndex
}
