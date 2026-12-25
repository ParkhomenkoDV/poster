package proto

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
)

// unhex разбирает эталонную последовательность байт из hex.
func unhex(tb testing.TB, s string) []byte {
	tb.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		tb.Fatalf("разбор эталонного hex %q: %v", s, err)
	}
	return b
}

// TestMarshalGolden сверяет кодирование с эталонными байтами.
//
// Эталон получен гугловым энкодером google.golang.org/protobuf v1.36.12 (dynamicpb по схеме response.proto)
func TestMarshalGolden(t *testing.T) {
	body300 := make([]byte, 300)
	for i := range body300 {
		body300[i] = byte('a' + i%26)
	}

	tests := []struct {
		name string
		want string
		resp Response
	}{
		{
			name: "все поля",
			resp: Response{Status: 200, Name: "1.json", Body: []byte(`{"key":"value"}`)},
			want: "08c8011206312e6a736f6e1a0f7b226b6579223a2276616c7565227d",
		},
		{
			name: "нулевое сообщение",
			resp: Response{},
			want: "",
		},
		{
			name: "без имени",
			resp: Response{Status: 500, Body: []byte("err")},
			want: "08f4031a03657272",
		},
		{
			name: "отрицательный статус кодируется знаковым varint",
			resp: Response{Status: -1, Name: "x"},
			want: "08ffffffffffffffffff01120178",
		},
		{
			name: "только статус",
			resp: Response{Status: 200},
			want: "08c801",
		},
		{
			name: "только имя",
			resp: Response{Name: "only-name"},
			want: "12096f6e6c792d6e616d65",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := MarshalAppend(nil, &test.resp)
			if want := unhex(t, test.want); !bytes.Equal(got, want) {
				t.Errorf("кодирование = %x, ожидалось %x", got, want)
			}
			if size := Size(&test.resp); size != uint(len(got)) {
				t.Errorf("Size = %d, длина кодирования %d", size, len(got))
			}
		})
	}

	t.Run("двухбайтовая длина тела", func(t *testing.T) {
		resp := Response{Status: 204, Name: "big.json", Body: body300}
		got := MarshalAppend(nil, &resp)
		prefix := unhex(t, "08cc0112086269672e6a736f6e1aac02")
		if !bytes.HasPrefix(got, prefix) {
			t.Errorf("префикс = %x, ожидалось %x...", got, prefix)
		}
		if size := Size(&resp); size != uint(len(got)) {
			t.Errorf("Size = %d, длина кодирования %d", size, len(got))
		}
	})
}

// TestRoundTrip проверяет чтение записанных значений.
func TestRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		resp Response
	}{
		{name: "обычный ответ", resp: Response{Status: 200, Name: "1.json", Body: []byte(`{"ok":true}`)}},
		{name: "пустое сообщение", resp: Response{}},
		{name: "нулевой статус", resp: Response{Name: "1.json", Body: []byte("x")}},
		{name: "статус 500", resp: Response{Status: 500, Body: []byte("oops")}},
		{name: "max int32", resp: Response{Status: 2147483647, Name: "max.json"}},
		{name: "min int32", resp: Response{Status: -2147483648}},
		{name: "тело с байтами нулями", resp: Response{Status: 200, Body: []byte{0x00, 0x01, 0x00, 0xff}}},
		{name: "длинное тело", resp: Response{Status: 200, Body: bytes.Repeat([]byte("ab"), 70000)}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := MarshalAppend(nil, &test.resp)

			var got Response
			if err := Unmarshal(data, &got); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if got.Status != test.resp.Status {
				t.Errorf("Status = %d, ожидалось %d", got.Status, test.resp.Status)
			}
			if got.Name != test.resp.Name {
				t.Errorf("Name = %q, ожидалось %q", got.Name, test.resp.Name)
			}
			if !bytes.Equal(got.Body, test.resp.Body) && !(len(got.Body) == 0 && len(test.resp.Body) == 0) {
				t.Errorf("Body = %d байт, ожидалось %d байт", len(got.Body), len(test.resp.Body))
			}
		})
	}
}

// TestUnmarshalErrors проверяет отказ на битых данных.
func TestUnmarshalErrors(t *testing.T) {
	tests := []struct {
		want error
		name string
		data []byte
	}{
		{name: "обрезанный тег", data: []byte{0x80}, want: ErrTruncated},
		{name: "обрезанное значение status", data: []byte{0x08}, want: ErrTruncated},
		{name: "нулевой номер поля", data: []byte{0x00, 0x01}, want: ErrInvalidTag},
		{name: "переполнение varint статуса", data: []byte{0x08, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}, want: ErrInvalidTag},
		{name: "номер поля больше uint32", data: []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x00}, want: ErrInvalidTag},
		{name: "статус вне диапазона int32", data: []byte{0x08, 0x80, 0x80, 0x80, 0x80, 0x10}, want: ErrFieldOverflow},
		{name: "длина тела больше буфера", data: []byte{0x1a, 0x0a, 'a', 'b', 'c'}, want: ErrTruncated},
		{name: "обрезанная длина тела", data: []byte{0x1a, 0x80}, want: ErrTruncated},
		{name: "обрезанное fixed32", data: []byte{0x15, 0x01, 0x02}, want: ErrTruncated},
		{name: "обрезанное fixed64", data: []byte{0x19, 0x01, 0x02}, want: ErrTruncated},
		{name: "тип проводки start_group", data: []byte{0x0b, 0x01}, want: ErrUnsupportedWire},
		{name: "тип проводки 6", data: []byte{0x0e, 0x01}, want: ErrUnsupportedWire},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var got Response
			err := Unmarshal(test.data, &got)
			if err == nil {
				t.Fatalf("ожидалась ошибка %v, получено %+v", test.want, got)
			}
			if !errors.Is(err, test.want) {
				t.Errorf("ошибка = %v, ожидалось %v", err, test.want)
			}
		})
	}
}

// TestUnmarshalSkipsUnknownFields проверяет, что незнакомые поля пропускаются.
func TestUnmarshalSkipsUnknownFields(t *testing.T) {
	data := []byte{
		0x08, 0xc8, 0x01, // status = 200
		0x20, 0x01, // поле 4, varint
		0x2a, 0x02, 'h', 'i', // поле 5, bytes
		0x35, 0x01, 0x02, 0x03, 0x04, // поле 6, fixed32
		0x39, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, // поле 7, fixed64
		0x12, 0x01, 'x', // name = "x"
	}

	var got Response
	if err := Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Status != 200 {
		t.Errorf("Status = %d, ожидалось 200", got.Status)
	}
	if got.Name != "x" {
		t.Errorf("Name = %q, ожидалось %q", got.Name, "x")
	}
}

// TestUnmarshalLastValueWins проверяет семантику повторяющегося поля.
func TestUnmarshalLastValueWins(t *testing.T) {
	data := append(MarshalAppend(nil, &Response{Status: 200, Name: "first"}),
		MarshalAppend(nil, &Response{Status: 503, Name: "second"})...)

	var got Response
	if err := Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Status != 503 || got.Name != "second" {
		t.Errorf("разобрано %+v, ожидалось последнее значение (503, second)", got)
	}
}

// TestUnmarshalResetsDestination проверяет обнуление приёмника перед разбором.
func TestUnmarshalResetsDestination(t *testing.T) {
	dst := Response{Status: 200, Name: "old.json", Body: []byte("old")}
	if err := Unmarshal(nil, &dst); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if dst.Status != 0 || dst.Name != "" || dst.Body != nil {
		t.Errorf("после разбора пустых данных осталось %+v", dst)
	}
}

// TestUnmarshalCopiesBody проверяет, что Body не указывает на входной буфер.
func TestUnmarshalCopiesBody(t *testing.T) {
	data := MarshalAppend(nil, &Response{Status: 200, Body: []byte("payload")})

	var got Response
	if err := Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(got.Body) == 0 {
		t.Fatal("Body пустое")
	}
	got.Body[0] = 'X'
	if !bytes.Contains(data, []byte("payload")) {
		t.Error("изменение Body повредило входной буфер — кодирование и разбор делат память")
	}
}

// TestMarshalAppendReusesBuffer проверяет дописывание в чужой буфер без аллокаций.
func TestMarshalAppendReusesBuffer(t *testing.T) {
	dst := make([]byte, 0, 128)
	resp := &Response{Status: 200, Name: "1.json", Body: []byte(`{"a":1}`)}

	if allocs := testing.AllocsPerRun(100, func() {
		dst = MarshalAppend(dst[:0], resp)
	}); allocs != 0 {
		t.Errorf("аллокаций = %v, ожидалось 0", allocs)
	}

	head := MarshalAppend(nil, &Response{Name: "head"})
	both := MarshalAppend(head, resp)
	if !bytes.HasPrefix(both, head) {
		t.Error("MarshalAppend не сохранил содержимое dst")
	}
}

// FuzzUnmarshal проверяет декодер, написанный вручную:
// разбор не должен паниковать на произвольных байтах,
// а разобранное сообщение — кодироваться и читаться обратно без потери полей.
// Без флага -fuzz выполняются только затравки.
func FuzzUnmarshal(f *testing.F) {
	seeds := []string{
		"", // пустой вход
		"08c8011206312e6a736f6e1a0f7b226b6579223a2276616c7565227d", // все поля
		"08ffffffffffffffff01120178",                               // отрицательный статус
		"08cc01",                                                   // только статус
		"0b01",                                                     // неподдерживаемая проводка
		"1a0a616263",                                               // обрезанное тело
		"f8ffffffff07",                                             // проводка fixed64 у последнего поля
	}
	for _, seed := range seeds {
		f.Add(unhex(f, seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		var got Response
		if err := Unmarshal(data, &got); err != nil {
			return
		}

		out := MarshalAppend(nil, &got)
		if size := Size(&got); size != uint(len(out)) {
			t.Errorf("Size = %d, длина кодирования %d", size, len(out))
		}

		var again Response
		if err := Unmarshal(out, &again); err != nil {
			t.Fatalf("повторный разбор кодирования %+v: %v", got, err)
		}
		if again.Status != got.Status {
			t.Errorf("Status = %d, ожидалось %d", again.Status, got.Status)
		}
		if again.Name != got.Name {
			t.Errorf("Name = %q, ожидалось %q", again.Name, got.Name)
		}
		if !bytes.Equal(again.Body, got.Body) {
			t.Errorf("Body = %d байт, ожидалось %d байт", len(again.Body), len(got.Body))
		}
	})
}
