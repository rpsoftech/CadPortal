# bulkupload

Adds designs, their sizes and their photos to the CAD portal from a CSV file and a folder of
photos. It uses the portal's own API with your login, so the same checks apply as the Catalog's
Import button. Nothing is saved on your computer.

## The CSV

The first line holds the column names. Their order doesn't matter, and capitals don't count:

```
code,name,category,size,ref_weight_g,ref_metal,locked_alloy,photo
Ganesh-1-1,Ganesh Ji design 1,Idols,Size 1,10.5,22KY,,IMG_2041.jpg
Lakshmi-1-1,Lakshmi Ji design 1,Idols,Size 1,8.2,22KY,999,
```

- `code` is required on every row.
- `photo` (optional) is the photo's file name, with or without `.jpg`. Leave it empty to use photos
  named after the code. With it, codes, names and categories can change without renaming photos.
- `locked_alloy` (optional) locks the design to one alloy (an alloy code from Master data); order
  entry then offers only that alloy. It needs the portal version with the alloy lock.
- New designs need `category` and either `ref_weight_g` with `ref_metal` (an alloy code from
  Master data, such as 22KY), or `volume_mm3`. `tags` is optional, with several separated by `;`.
- A code that is already in the portal is left as it is, except for its size and photos.
- Repeating a new design's code on another row adds a variation, as in the Catalog import.

## The photos

A row takes the photo named in its `photo` column, plus more with `_2`, `_3` after that name
(`IMG_2041.jpg`, `IMG_2041_2.jpg`). With the column empty, a row takes the photos named after its
code: `Ganesh-1-1.jpg`, then `Ganesh-1-1_2.jpg`, `Ganesh-1-1_3.jpg` (JPEG, PNG or WebP; capitals
don't matter). The dry run lists any photo name that isn't in the folder. A design holds at most
5 photos and videos. A photo whose file name the design already has is skipped, so running it
again is safe.

## Running it

The first run is a dry run: it lists what it would add, change and upload, and changes nothing.
Run it again with `-apply` to make the changes. It asks for the portal address, your email and
your password (the password isn't shown as you type). You need an Admin or Designer login.

Windows (PowerShell, in the folder with the file):

```
.\bulkupload-windows-amd64.exe -csv designs.csv -photos .\photos
.\bulkupload-windows-amd64.exe -csv designs.csv -photos .\photos -apply
```

Mac (Terminal, in the folder with the file; use `-darwin-amd64` on an Intel Mac):

```
chmod +x bulkupload-darwin-arm64 && xattr -d com.apple.quarantine bulkupload-darwin-arm64
./bulkupload-darwin-arm64 -csv designs.csv -photos ./photos
./bulkupload-darwin-arm64 -csv designs.csv -photos ./photos -apply
```

With Go installed you can also run it from `backend/`: `go run ./cmd/bulkupload -csv ... -photos ...`.

Options: `-url` and `-email` (or `CADPORTAL_URL`, `CADPORTAL_EMAIL`), `-pause` between uploads
(default 300ms). `CADPORTAL_TOKEN` can hold a login token instead of signing in.

Build the files: from `backend/`,
`GOOS=windows GOARCH=amd64 go build -o bulkupload-windows-amd64.exe ./cmd/bulkupload`
(and `GOOS=darwin GOARCH=arm64` / `amd64`).
