# pii-redactor

Type:  tool
Stack: GO 1.22, STDLIB ONLY, OOXML, EVAL HARNESS

Redacts personal data out of .docx files by unzipping the OOXML, parsing
word/document.xml, replacing values with deterministic fakes and repacking the
archive. Hybrid detection — regex, a gazetteer and an address detector —
chosen over NER and argued for in the README, with an eval command that scores
its own precision, recall and F1 against ground truth.

## Links

Source: https://github.com/sarbojitrana/pii-redactor

## Example

$ go run ./cmd/redact -in intake.docx

detect   regex 41 · gazetteer 12 · address 6
map      59 values → deterministic fakes
write    word/document.xml repacked

$ go run ./cmd/eval
precision 0.94   recall 0.89   f1 0.91
