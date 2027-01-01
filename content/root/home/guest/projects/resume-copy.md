# resume-copy

Type:  cli
Stack: GO, DRIVE API, OAUTH DESKTOP

Copies a master resume inside Google Drive, appends the company name to the
filename, sets link-view sharing and prints the link — one command per
application instead of six clicks. OAuth desktop flow, token cached locally,
credentials never committed.

## Links

Source: https://github.com/sarbojitrana/resume-copy

## Example

$ resume-copy "Acme Corp"

copy    Resume.pdf → Resume_Acme Corp.pdf
share   anyone with the link · view
https://drive.google.com/file/d/1I8wl4w…
