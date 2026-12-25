# bulkupload

Adds designs, their sizes and their photos to the CAD portal from a CSV file and a folder of
photos. It uses the portal's own API with your login, so the same checks apply as the Catalog's
Import button. Nothing is saved on your computer.

## The CSV

The first line holds the column names. Their order doesn't matter, and capitals don't count:

```
code,name,category,size,ref_weight_g,ref_metal
Ganesh-1-1,Ganesh Ji design 1,Pendants,Size 1,10.5,22KY
```

- `code` is required on every row, because photos are matched to it.
- `locked_alloy` (optional) locks the design to one alloy (an alloy code from Master data); order
  entry then offers only that alloy. It needs the portal version with the alloy lock.
- New designs need `category` and either `ref_weight_g` with `ref_metal` (an alloy code from
  Master data, such as 22KY), or `volume_mm3`. `tags` is optional, with several separated by `;`.
- A code that is already in the portal is left as it is, except for its size and photos.
- Repeating a new design's code on another row adds a variation, as in the Catalog import.

## The photos

Name each photo after its design code: `Ganesh-1-1.jpg`, then `Ganesh-1-1_2.jpg`,
`Ganesh-1-1_3.jpg` for more (JPEG, PNG or WebP; capitals don't matter). A design holds at most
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
