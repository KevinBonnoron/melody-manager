package devices

import "testing"

func TestAPlayheadReachesEveryStreamOfItsOwnerAndNobodyElse(t *testing.T) {
	svc := New(func() string { return "http://example.test" })
	_, _, mine, unsubscribeMine := svc.Subscribe("kev")
	defer unsubscribeMine()
	_, _, other, unsubscribeOther := svc.Subscribe("kev")
	defer unsubscribeOther()
	_, _, stranger, unsubscribeStranger := svc.Subscribe("someone-else")
	defer unsubscribeStranger()

	want := Playhead{Track: "a", Position: 12, PositionAt: "2026-09-19T12:00:11Z", BeganAt: "2026-09-19T12:00:00Z"}
	svc.PublishPlayhead("kev", want)

	for name, stream := range map[string]<-chan Playhead{"first": mine, "second": other} {
		select {
		case got := <-stream:
			if got != want {
				t.Fatalf("%s stream got %+v, want %+v", name, got, want)
			}
		default:
			t.Fatalf("%s stream of the owner heard nothing", name)
		}
	}
	select {
	case got := <-stranger:
		t.Fatalf("another account heard %+v", got)
	default:
	}
}

func TestAStreamThatFellBehindHearsTheLatestPlayhead(t *testing.T) {
	svc := New(func() string { return "http://example.test" })
	_, _, stream, unsubscribe := svc.Subscribe("kev")
	defer unsubscribe()

	for position := 1; position <= cap(stream)+3; position++ {
		svc.PublishPlayhead("kev", Playhead{Track: "a", Position: float64(position)})
	}

	var last Playhead
	for len(stream) > 0 {
		last = <-stream
	}
	if last.Position != float64(cap(stream)+3) {
		t.Fatalf("last playhead heard = %+v", last)
	}
}
