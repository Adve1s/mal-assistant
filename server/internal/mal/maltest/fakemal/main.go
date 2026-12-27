// Command fakemal is a fake MAL API to try the website with. The README says how.
package main

import (
	"log"
	"net/http"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/mal/maltest"
)

const address = "127.0.0.1:8081"

// slowAnswer is under the time that the MAL client waits for an answer. Three slow lists at
// once keep the third visitor waiting for longer than allowed.
const slowAnswer = 12 * time.Second

func main() {
	fake := &maltest.Server{}
	var list []maltest.Entry
	for i, id := range []int{16498, 1535, 5114, 9253, 30276, 11061, 1, 199, 431, 32281, 4224, 2904} {
		list = append(list, maltest.Entry{ID: id, Status: "completed", Score: 6 + i%5})
	}
	fake.SetList("demo", list...)
	fake.SetList("slow", list...)
	fake.SetList("few", list[:5]...)
	var many []maltest.Entry // All liked, because they have the same score.
	for _, id := range []int{16498, 1535, 5114, 9253, 30276, 11061, 1, 199, 431, 32281, 28851, 23273, 32182, 6547, 20583, 30, 33352, 38691, 37521, 2001, 13601, 34599} {
		many = append(many, maltest.Entry{ID: id, Status: "completed", Score: 9})
	}
	for _, id := range []int{457, 7785, 2251, 35557, 37779, 40748, 52991, 51553} {
		many = append(many, maltest.Entry{ID: id, Status: "plan_to_watch"})
	}
	fake.SetList("many", many...)
	fake.SetList("empty")
	fake.SetPrivate("private")

	mux := http.NewServeMux()
	mux.Handle("/", fake)
	mux.HandleFunc("GET /users/slow/animelist", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(slowAnswer):
			fake.ServeHTTP(w, r)
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("GET /users/broken/animelist", maltest.Answer(http.StatusInternalServerError, ""))
	mux.HandleFunc("GET /users/blocked/animelist", maltest.Answer(http.StatusTooManyRequests, ""))

	log.Printf("fake MAL on http://%s", address)
	log.Fatal(http.ListenAndServe(address, mux))
}
