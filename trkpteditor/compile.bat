set CGO_ENABLED=0

rem The version number is defined in version.go.
for /f "tokens=3 delims== " %%v in ('findstr /b /c:"const VERSION" version.go') do set VERSION=%%~v

if not exist build mkdir build
svgrender ..\trkpt.svg 256 128 64 48 32 16 --destination build
icoconvert build\trkpt_*.png --output build\trkpteditor.ico
go run github.com/tc-hib/go-winres@v0.3.3 simply --icon build\trkpteditor.ico --out build\rsrc --manifest none --arch amd64 --product-name trkpteditor --product-version %VERSION% --file-version %VERSION% --file-description "trkpt database viewer and editor"

rem Go only finds the .syso file if it is next to the source code.
move /y build\rsrc_windows_amd64.syso . > nul
go build -buildvcs=false -trimpath -ldflags="-s -w -H=windowsgui" -o trkpteditor.exe .
del rsrc_windows_amd64.syso

rem Under deepseek's working directory, this may be needed to restore the
rem folder's trust level:
rem icacls "." /setintegritylevel "(OI)(CI)M" /T /C

rmdir /s /q build
