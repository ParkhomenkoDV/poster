package proto

import "testing"

// BenchmarkMarshalAppend измеряет стоимость кодирования конверта без дискового I/O.
func BenchmarkMarshalAppend(b *testing.B) {
	responses := []struct {
		name string
		resp Response
	}{
		{name: "small", resp: Response{Status: 200, Name: "1.json", Body: []byte(`{"status":"ok"}`)}},
		{name: "4KiB", resp: Response{Status: 200, Name: "1.json", Body: make([]byte, 4<<10)}},
		{name: "64KiB", resp: Response{Status: 200, Name: "1.json", Body: make([]byte, 64<<10)}},
	}

	for _, r := range responses {
		b.Run(r.name, func(b *testing.B) {
			buf := make([]byte, 0, Size(&r.resp))
			resp := r.resp

			b.ResetTimer()
			for range b.N {
				buf = MarshalAppend(buf[:0], &resp)
			}
			if uint(len(buf)) != Size(&resp) {
				b.Fatalf("длина кодирования %d, ожидалось %d", len(buf), Size(&resp))
			}
		})
	}
}

// BenchmarkUnmarshal измеряет разбор готового конверта — стоимость, которую платит читатель файлов responses/*.pb.
// В отличие от кодирования, Body копируется, поэтому аллокации здесь нормальны.
func BenchmarkUnmarshal(b *testing.B) {
	responses := []struct {
		name string
		resp Response
	}{
		{name: "small", resp: Response{Status: 200, Name: "1.json", Body: []byte(`{"status":"ok"}`)}},
		{name: "4KiB", resp: Response{Status: 200, Name: "1.json", Body: make([]byte, 4<<10)}},
		{name: "64KiB", resp: Response{Status: 200, Name: "1.json", Body: make([]byte, 64<<10)}},
	}

	for _, r := range responses {
		b.Run(r.name, func(b *testing.B) {
			data := MarshalAppend(nil, &r.resp)
			var got Response

			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			b.ResetTimer()

			for range b.N {
				if err := Unmarshal(data, &got); err != nil {
					b.Fatalf("Unmarshal: %v", err)
				}
			}
		})
	}
}
