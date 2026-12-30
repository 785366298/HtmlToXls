package core

// OfficeArt containers may continue in later MSODRAWING records. The OBJ
// following each ClientData is a BIFF sibling and never counts in Escher sizes.
func escherHeader(v, instance, kind, n int) []byte { return dword(words(instance<<4|v, kind), n) }
func escher(v, instance, kind int, data []byte) []byte {
	return append(escherHeader(v, instance, kind, len(data)), data...)
}
func (b *Book) drawingGroup() []byte {
	dg, count, spidMax := 0, 0, 0
	var clusters []byte
	for _, s := range b.Sheets {
		if len(s.pictures) == 0 {
			continue
		}
		dg++
		n := len(s.pictures) + 1
		count += n
		spidMax = dg*1024 + n
		clusters = dword(dword(clusters, dg), n)
	}
	var data []byte
	for _, v := range []int{spidMax, dg + 1, count, dg} {
		data = dword(data, v)
	}
	dgg := escher(0, 0, 0xf006, append(data, clusters...))
	var store []byte
	for _, m := range b.media {
		kind, instance := 6, 0x6e0
		if m.jpeg {
			kind, instance = 5, 0x46a
		}
		blip := escherHeader(0, instance, 0xf018+kind, 17+len(m.data))
		blip = append(blip, m.uid[:]...)
		blip = append(blip, 0xff)
		blip = append(blip, m.data...)
		bse := append([]byte{byte(kind), byte(kind)}, m.uid[:]...)
		bse = word(bse, 0xff)
		bse = dword(bse, len(blip))
		bse = dword(bse, m.refs)
		bse = append(bse, make([]byte, 8)...)
		store = append(store, escher(2, kind, 0xf007, append(bse, blip...))...)
	}
	dgg = append(dgg, escher(15, len(b.media), 0xf001, store)...)
	return escher(15, 0, 0xf000, dgg)
}
func (p shape) drawing(id int) []byte {
	body := escher(2, 75, 0xf00a, dword(dword(nil, id), 0xa00))
	props := dword(words(0x4104), p.id)
	n := 1
	if p.alt != "" {
		desc := word(wide(nil, p.alt), 0)
		props = dword(word(props, 0x8381), len(desc))
		props = append(props, desc...)
		n++
	}
	body = append(body, escher(3, n, 0xf00b, props)...)
	anchor := append(words(0), words(p.anchor[:]...)...)
	body = append(body, escher(0, 0, 0xf010, anchor)...)
	body = append(body, escher(0, 0, 0xf011, nil)...)
	return escher(15, 0, 0xf004, body)
}
func (s *Sheet) draw(o *output, dg int) {
	root := dg * 1024
	group := escher(1, 0, 0xf009, make([]byte, 16))
	group = append(group, escher(2, 0, 0xf00a, dword(dword(nil, root), 5))...)
	group = escher(15, 0, 0xf004, group)
	data := make([][]byte, len(s.pictures))
	size := len(group)
	for i, p := range s.pictures {
		data[i] = p.drawing(root + i + 1)
		size += len(data[i])
	}
	dgAtom := escher(0, dg, 0xf008, dword(dword(nil, len(data)+1), root+len(data)))
	prefix := escherHeader(15, 0, 0xf002, len(dgAtom)+8+size)
	prefix = append(prefix, dgAtom...)
	prefix = append(prefix, escherHeader(15, 0, 0xf003, size)...)
	prefix = append(prefix, group...)
	data[0] = append(prefix, data[0]...)
	for i, b := range data {
		o.record(0xec, b)
		o.rec(0x5d, 0x15, 18, 8, i+1, 0x6011, 0, 0, 0, 0, 0, 0, 0x07, 2, 0xffff, 0x08, 2, 1, 0, 0)
	}
}
