package journal

import (
	"bufio"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"time"
)

// ID 是一筆的編號。
type ID [16]byte

// Kind 是一段資料的種類。
type Kind uint8

const (
	kindState Kind = 1 // 目前的樣子，有變就再寫一份
	kindEnd   Kind = 2 // 結束：最後的樣子，和各段在哪裡

	// First 之後的給呼叫的人用，寫的是什麼這裡不管。
	First Kind = 16
)

// 每一段前面有：長度 4、檢查碼 4、種類 1、編號 16。檢查碼算種類之後的全部。
const headSize = 4 + 4 + 1 + 16

var table = crc32.MakeTable(crc32.Castagnoli)

func frame(kind Kind, id ID, data ...[]byte) []byte {
	n := 0
	for _, d := range data {
		n += len(d)
	}
	b := make([]byte, headSize, headSize+n)
	b[8] = byte(kind)
	copy(b[9:], id[:])
	for _, d := range data {
		b = append(b, d...)
	}
	binary.LittleEndian.PutUint32(b, uint32(n))
	binary.LittleEndian.PutUint32(b[4:], crc32.Checksum(b[8:], table))
	return b
}

var errDamaged = errors.New("damaged")

// head 看一段的開頭，回傳資料有多長。
func head(b []byte) (kind Kind, id ID, n int64, ok bool) {
	kind = Kind(b[8])
	copy(id[:], b[9:headSize])
	return kind, id, int64(binary.LittleEndian.Uint32(b)), kind == kindState || kind == kindEnd || kind >= First
}

// part 是一段在檔案的哪裡，size 是資料的長度。
type part struct {
	kind Kind
	at   int64
	size uint32
}

// readPart 讀一段的資料。檔案換過，或壞掉了，內容就會對不起來。
func readPart(f io.ReaderAt, id ID, p part) ([]byte, error) {
	b := make([]byte, headSize+int(p.size))
	if _, err := f.ReadAt(b, p.at); err != nil {
		return nil, err
	}
	if kind, got, n, ok := head(b); !ok || kind != p.kind || got != id || n != int64(p.size) || crc32.Checksum(b[8:], table) != binary.LittleEndian.Uint32(b[4:]) {
		return nil, errDamaged
	}
	return b[headSize:], nil
}

// ending 是「結束」那一段的資料：時間 8、有幾段 4、每一段 13，後面是最後的樣子。
const endingSize, partSize = 8 + 4, 1 + 8 + 4

func ending(at time.Time, parts []part) []byte {
	b := make([]byte, 0, endingSize+partSize*len(parts))
	b = binary.LittleEndian.AppendUint64(b, uint64(at.UnixMicro()))
	b = binary.LittleEndian.AppendUint32(b, uint32(len(parts)))
	for _, p := range parts {
		b = append(b, byte(p.kind))
		b = binary.LittleEndian.AppendUint64(b, uint64(p.at))
		b = binary.LittleEndian.AppendUint32(b, p.size)
	}
	return b
}

// Entry 是寫完的一筆。
type Entry struct {
	ID    ID
	At    time.Time // 什麼時候結束的
	State []byte
	parts []part
	path  string
	place int64 // 「結束」在哪裡
}

// Size 是這一筆在檔案裡用了幾個 byte。
func (e *Entry) Size() int64 {
	n := int64(headSize + len(e.State))
	for _, p := range e.parts {
		n += int64(headSize) + int64(p.size)
	}
	return n
}

// likely 是一次先讀多少。大部分的「結束」都比這個短，不用讀第二次。
const likely = 4 << 10

// readEnd 讀 at 那裡的「結束」。
func readEnd(f io.ReaderAt, path string, at int64) (*Entry, error) {
	b := make([]byte, likely)
	n, err := f.ReadAt(b, at)
	if n < headSize {
		return nil, errors.Join(errDamaged, err)
	}
	b = b[:n]
	kind, id, size, _ := head(b)
	if kind != kindEnd {
		return nil, errDamaged
	}
	if all := headSize + size; all > int64(n) {
		if n < likely { // 檔案已經到底了
			return nil, errDamaged
		}
		more := make([]byte, all)
		copy(more, b)
		if _, err := f.ReadAt(more[n:], at+int64(n)); err != nil {
			return nil, err
		}
		b = more
	} else {
		b = b[:all]
	}
	if crc32.Checksum(b[8:], table) != binary.LittleEndian.Uint32(b[4:]) {
		return nil, errDamaged
	}
	e, err := parseEnd(id, path, b[headSize:])
	if err == nil {
		e.place = at
	}
	return e, err
}

func parseEnd(id ID, path string, b []byte) (*Entry, error) {
	if len(b) < endingSize {
		return nil, errDamaged
	}
	e := &Entry{ID: id, path: path, At: time.UnixMicro(int64(binary.LittleEndian.Uint64(b)))}
	n := int(binary.LittleEndian.Uint32(b[8:]))
	if b = b[endingSize:]; len(b)/partSize < n {
		return nil, errDamaged
	}
	e.parts = make([]part, n)
	for i := range e.parts {
		e.parts[i] = part{Kind(b[0]), int64(binary.LittleEndian.Uint64(b[1:])), binary.LittleEndian.Uint32(b[9:])}
		b = b[partSize:]
	}
	e.State = b
	return e, nil
}

// scan 從頭一段一段看，看到對不起來的為止，回傳好的有多長。data 下一段就不能用了。
func scan(f *os.File, each func(kind Kind, id ID, at int64, data []byte) error) (good int64, err error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	r := bufio.NewReaderSize(io.NewSectionReader(f, 0, info.Size()), 1<<20)
	var h [headSize]byte
	var data []byte
	for {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return good, ended(err)
		}
		kind, id, n, ok := head(h[:])
		if !ok || good+headSize+n > info.Size() {
			return good, nil
		}
		if int64(cap(data)) < n {
			data = make([]byte, n)
		}
		data = data[:n]
		if _, err := io.ReadFull(r, data); err != nil {
			return good, ended(err)
		}
		if crc32.Update(crc32.Checksum(h[8:], table), table, data) != binary.LittleEndian.Uint32(h[4:]) {
			return good, nil
		}
		if err := each(kind, id, good, data); err != nil {
			return good, err
		}
		good += headSize + n
	}
}

// ended 是檔案到底了，不算錯。
func ended(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}
	return err
}
