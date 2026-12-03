package routes

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

func TestPlaylistOwnerSetsAnImageAsCover(t *testing.T) {
	pb, handler := usersTestHandler(t)
	users, err := pb.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	playlists := core.NewBaseCollection("playlists")
	playlists.Fields.Add(
		&core.TextField{Name: "name", Required: true},
		&core.TextField{Name: "origin"},
		&core.RelationField{Name: "owner", CollectionId: users.Id, MaxSelect: 1},
		&core.FileField{Name: "cover", MaxSelect: 1, MimeTypes: []string{"image/jpeg", "image/png", "image/webp"}},
	)
	if err := pb.Save(playlists); err != nil {
		t.Fatal(err)
	}
	alice := core.NewRecord(users)
	alice.Set("email", "alice@example.com")
	alice.Set("password", "1234567890")
	alice.Set("passwordConfirm", "1234567890")
	alice.Set("role", "user")
	if err := pb.Save(alice); err != nil {
		t.Fatal(err)
	}
	playlist := core.NewRecord(playlists)
	playlist.Set("name", "Encore 2026")
	playlist.Set("owner", alice.Id)
	if err := pb.Save(playlist); err != nil {
		t.Fatal(err)
	}
	token := sessionLogin(t, handler, alice.Email(), "1234567890", "Firefox/1.0")

	upload := func(filename string, content []byte) int {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("cover", filename)
		if err != nil {
			t.Fatal(err)
		}
		part.Write(content)
		form.Close()
		req := httptest.NewRequest(http.MethodPut, "/api/playlists/"+playlist.Id+"/cover", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response.Code
	}
	cover := func() string {
		t.Helper()
		fresh, err := pb.FindRecordById("playlists", playlist.Id)
		if err != nil {
			t.Fatal(err)
		}
		return fresh.GetString("cover")
	}

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}

	if code := upload("cover.png", encoded.Bytes()); code != http.StatusOK {
		t.Fatalf("uploading a PNG answered %d, want 200", code)
	}
	first := cover()
	if first == "" {
		t.Fatal("the playlist has no cover after the upload")
	}

	if code := upload("notes.txt", []byte("not an image")); code != http.StatusBadRequest {
		t.Fatalf("uploading text answered %d, want 400", code)
	}
	if cover() != first {
		t.Fatal("a refused upload replaced the cover")
	}

	if code := upload("again.png", encoded.Bytes()); code != http.StatusOK {
		t.Fatalf("replacing the cover answered %d, want 200", code)
	}
	if second := cover(); second == "" || second == first {
		t.Fatalf("cover = %q after replacing %q, want a new file", second, first)
	}
}
