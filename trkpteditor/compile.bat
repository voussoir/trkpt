set CGO_ENABLED=0

rem The version number is defined in version.go.
for /f "tokens=3 delims== " %%v in ('findstr /b /c:"const VERSION" version.go') do set VERSION=%%~v

svgrender ..\trkpt.svg 256 128 64 48 32 16 --destination .
icoconvert trkpt_*.png --output trkpteditor.ico
go run github.com/tc-hib/go-winres@v0.3.3 simply --icon trkpteditor.ico --manifest none --arch amd64 --product-name trkpteditor --product-version %VERSION% --file-version %VERSION% --file-description "trkpt database viewer and editor"
go build -buildvcs=false -trimpath -ldflags="-s -w -H=windowsgui" -o trkpteditor.exe .

recycle trkpt_*.png trkpteditor.ico *.syso
