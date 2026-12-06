# test-phase5.ps1: automated checks for the admin API.
# Run from the project root while the app is running.

$base = "http://localhost:8080/api"
$script:pass = 0
$script:fail = 0

# Sends one request with curl.exe and returns the HTTP status code and body.
function Call($method, $url, $json) {
    $respFile = Join-Path $env:TEMP "resp5.json"
    $reqFile  = Join-Path $env:TEMP "req5.json"
    if ($script:token) { $curlArgs += @("-H", "X-Admin-Token: $($script:token)") }
    if ($json) {
        # Write JSON without a BOM, because a BOM makes the JSON invalid
        [IO.File]::WriteAllText($reqFile, $json, (New-Object Text.UTF8Encoding $false))
        $curlArgs += @("-H", "Content-Type: application/json", "--data-binary", "@$reqFile")
    }
    $curlArgs += $url
    $code = & curl.exe @curlArgs
    $body = Get-Content $respFile -Raw
    return @{ Code = [int]$code; Body = $body }
}

function ShowJson($theatre, $movie, $date, $time) {
    return (@{ theatreId = $theatre; movieId = $movie; date = $date; time = $time } | ConvertTo-Json -Compress)
}

function Check($name, $res, $expectCode, $expectText) {
    $ok = ($res.Code -eq $expectCode)
    if ($ok -and $expectText) { $ok = ($res.Body -like "*$expectText*") }
    if ($ok) { $script:pass++; Write-Host "PASS  $name" -ForegroundColor Green }
    else {
        $script:fail++
        Write-Host "FAIL  $name (got $($res.Code), wanted $expectCode $expectText)" -ForegroundColor Red
        Write-Host "      $($res.Body)"
    }
}

function Verdict($name, $cond) {
    if ($cond) { $script:pass++; Write-Host "PASS  $name" -ForegroundColor Green }
    else { $script:fail++; Write-Host "FAIL  $name" -ForegroundColor Red }
}

# ---------- Admin login (the admin endpoints need a token) ----------
Check "Admin endpoint without a token -> 401" (Call POST "$base/admin/shows" '{"theatreId":1,"movieId":1,"date":"2027-01-10","time":"10:00"}') 401 "admin_required"
Check "Wrong admin password -> 401" (Call POST "$base/admin/login" '{"password":"wrong"}') 401 "invalid_password"
$login = Call POST "$base/admin/login" '{"password":"admin"}'
Check "Correct admin password -> 200 with a token" $login 200 "token"
$script:token = ($login.Body | ConvertFrom-Json).token

# ---------- Setup ----------
$movies = @(Invoke-RestMethod "$base/movies")
$doom = ($movies | Where-Object { $_.title -eq "Doomsday" }).id        # 158 minutes
$dune = ($movies | Where-Object { $_.title -eq "Dune - Part 3" }).id   # 125 minutes
$d = (Get-Date).AddDays(30).ToString("yyyy-MM-dd")
Write-Host "Testing on $d (30 days ahead). Doomsday id=$doom, Dune id=$dune`n"

# Clean leftovers from an earlier failed run
foreach ($t in 1, 2) {
    foreach ($s in @(Invoke-RestMethod "$base/theatres/$t/shows?date=$d")) {
        Call DELETE "$base/admin/shows/$($s.id)" $null | Out-Null
    }
}

# ---------- Movies ----------
Check "List movies -> 200" (Call GET "$base/movies" $null) 200 "Doomsday"

# ---------- Create ----------
# Doomsday 10:00 -> ends 12:38
$r = Call POST "$base/admin/shows" (ShowJson 1 $doom $d "10:00")
Check "Create show -> 201" $r 201 "Doomsday"
$showA = ($r.Body | ConvertFrom-Json).id
$list = @(Invoke-RestMethod "$base/theatres/1/shows?date=$d")
Verdict "New show appears in the theatre's show list" ($list.id -contains $showA)

# ---------- Overlaps ----------
Check "Same start time -> 409"                  (Call POST "$base/admin/shows" (ShowJson 1 $dune $d "10:00")) 409 "show_overlap"
Check "Starts in the middle of the other -> 409" (Call POST "$base/admin/shows" (ShowJson 1 $dune $d "11:00")) 409 "show_overlap"
Check "Only 7 minutes after the other ends -> 409 (gap rule)" (Call POST "$base/admin/shows" (ShowJson 1 $dune $d "12:45")) 409 "show_overlap"
$r = Call POST "$base/admin/shows" (ShowJson 1 $dune $d "12:53")
Check "Exactly 15 minutes after the other ends -> 201" $r 201 "Dune"
$showB = ($r.Body | ConvertFrom-Json).id
$r = Call POST "$base/admin/shows" (ShowJson 2 $doom $d "10:00")
Check "Same time in a DIFFERENT theatre -> 201" $r 201 "Doomsday"
$showC = ($r.Body | ConvertFrom-Json).id

# ---------- Validation ----------
$yesterday = (Get-Date).AddDays(-1).ToString("yyyy-MM-dd")
$far = (Get-Date).AddDays(200).ToString("yyyy-MM-dd")
Check "Show in the past -> 400"        (Call POST "$base/admin/shows" (ShowJson 1 $doom $yesterday "10:00")) 400 "show_in_past"
Check "More than 90 days ahead -> 400" (Call POST "$base/admin/shows" (ShowJson 1 $doom $far "10:00")) 400 "date_too_far"
Check "Bad date format -> 400"         (Call POST "$base/admin/shows" (ShowJson 1 $doom "10-12-2026" "10:00")) 400 "invalid_datetime"
Check "Bad time (25:99) -> 400"        (Call POST "$base/admin/shows" (ShowJson 1 $doom $d "25:99")) 400 "invalid_datetime"
Check "Unknown theatre -> 404"         (Call POST "$base/admin/shows" (ShowJson 999 $doom $d "20:00")) 404 "theatre_not_found"
Check "Unknown movie -> 404"           (Call POST "$base/admin/shows" (ShowJson 1 999 $d "20:00")) 404 "movie_not_found"
Check "Malformed JSON -> 400"          (Call POST "$base/admin/shows" "{oops") 400 "invalid_json"

# ---------- Delete rules ----------
# Book a seat on show A, then try to delete the show
$seat = (Invoke-RestMethod "$base/shows/$showA/seats").seats[0].id
$bookJson = (@{ showId = $showA; name = "Admin Test"; phone = "9000000005"; seatIds = @($seat) } | ConvertTo-Json -Compress)
$r = Call POST "$base/bookings" $bookJson
Check "Book a seat on the new show -> 201" $r 201 "CONFIRMED"
$bookingId = ($r.Body | ConvertFrom-Json).id
Check "Delete a show with a booking -> 409" (Call DELETE "$base/admin/shows/$showA" $null) 409 "show_has_bookings"
Check "Cancel that booking -> 200" (Call POST "$base/bookings/$bookingId/cancel" '{"phone":"9000000005"}') 200 "CANCELLED"
Check "Delete the show now -> 200" (Call DELETE "$base/admin/shows/$showA" $null) 200 "deleted"
Check "Delete it again -> 404"     (Call DELETE "$base/admin/shows/$showA" $null) 404 "show_not_found"

$started = @(Invoke-RestMethod "$base/theatres/1/shows") | Where-Object { $_.started } | Select-Object -First 1
if ($started) {
    Check "Delete a show that has started -> 409" (Call DELETE "$base/admin/shows/$($started.id)" $null) 409 "show_started"
} else { Write-Host "SKIP  No started show today (run this later in the day)" -ForegroundColor Yellow }

# ---------- Clean up ----------
Call DELETE "$base/admin/shows/$showB" $null | Out-Null
Call DELETE "$base/admin/shows/$showC" $null | Out-Null

Write-Host "`n=============================="
Write-Host "PASSED: $script:pass   FAILED: $script:fail"
Write-Host "=============================="