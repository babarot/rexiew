package changes

import "container/list"

// kept holds values up to a limit of memory, and drops the one not asked for
// the longest to stay in it. The newest stays even when it is over the limit
// alone: it is what is on the screen.
type kept struct {
	limit, size int
	items       map[any]*list.Element // of *item
	order       list.List             // the last one used first
}

type item struct {
	key, value any
	size       int
}

// get is the value of key, or nil.
func (k *kept) get(key any) any {
	e, ok := k.items[key]
	if !ok {
		return nil
	}
	k.order.MoveToFront(e)
	return itemOf(e).value
}

func (k *kept) put(key, value any, size int) {
	if e, ok := k.items[key]; ok {
		k.drop(e)
	}
	if k.items == nil {
		k.items = map[any]*list.Element{}
	}
	k.items[key] = k.order.PushFront(&item{key, value, size})
	k.size += size
	for k.size > k.limit && k.order.Len() > 1 {
		k.drop(k.order.Back())
	}
}

func (k *kept) drop(e *list.Element) {
	it := itemOf(e)
	k.order.Remove(e)
	delete(k.items, it.key)
	k.size -= it.size
}

func itemOf(e *list.Element) *item {
	it, _ := e.Value.(*item) // put stores nothing else
	return it
}
