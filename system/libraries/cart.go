package libraries

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// CartStore dipenuhi *session.Session.
type CartStore interface {
	Userdata(k string) string
	SetUserdata(k, v string)
	UnsetUserdata(k string)
}

type CartItem struct {
	RowID    string            `json:"rowid"`
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Qty      int               `json:"qty"`
	Price    float64           `json:"price"`
	Options  map[string]string `json:"options,omitempty"`
	Subtotal float64           `json:"subtotal"`
}

// Cart = library cart CI3, disimpan di session.
type Cart struct {
	Store CartStore
	Key   string
}

func (c Cart) key() string {
	if c.Key == "" {
		return "cart_contents"
	}
	return c.Key
}

func (c Cart) Contents() []CartItem {
	var items []CartItem
	if s := c.Store.Userdata(c.key()); s != "" && json.Unmarshal([]byte(s), &items) != nil {
		return nil
	}
	return items
}

func (c Cart) save(items []CartItem) error {
	if len(items) == 0 {
		c.Store.UnsetUserdata(c.key())
		return nil
	}
	for i := range items {
		items[i].Subtotal = items[i].Price * float64(items[i].Qty)
	}
	b, err := json.Marshal(items)
	if err != nil {
		return err
	}
	c.Store.SetUserdata(c.key(), string(b))
	return nil
}

// Insert menambah barang; barang+opsi yang sama digabung jumlahnya.
func (c Cart) Insert(item CartItem) (string, error) {
	if item.ID == "" || strings.TrimSpace(item.Name) == "" || item.Qty <= 0 || item.Price < 0 {
		return "", errors.New("cart: id, name, qty > 0, dan price wajib diisi")
	}
	options, err := json.Marshal(item.Options)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(item.ID + "\x00" + string(options)))
	item.RowID = hex.EncodeToString(sum[:16])
	items := c.Contents()
	if i := slices.IndexFunc(items, func(x CartItem) bool { return x.RowID == item.RowID }); i >= 0 {
		item.Qty += items[i].Qty
		items[i] = item
	} else {
		items = append(items, item)
	}
	return item.RowID, c.save(items)
}

// Update mengubah jumlah; 0 menghapus baris.
func (c Cart) Update(rowID string, qty int) error {
	items := c.Contents()
	i := slices.IndexFunc(items, func(x CartItem) bool { return x.RowID == rowID })
	if i < 0 {
		return errors.New("cart: baris tidak ada")
	}
	if qty <= 0 {
		items = slices.Delete(items, i, i+1)
	} else {
		items[i].Qty = qty
	}
	return c.save(items)
}

func (c Cart) Remove(rowID string) error { return c.Update(rowID, 0) }
func (c Cart) Destroy()                  { c.Store.UnsetUserdata(c.key()) }

func (c Cart) Total() (total float64) {
	for _, i := range c.Contents() {
		total += i.Price * float64(i.Qty)
	}
	return total
}

func (c Cart) TotalItems() (n int) {
	for _, i := range c.Contents() {
		n += i.Qty
	}
	return n
}
