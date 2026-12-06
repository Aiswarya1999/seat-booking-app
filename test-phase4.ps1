# test-phase4.ps1: automated checks for the booking engine.
# Run from the project root while the app is running.

$base = "http://localhost:8080/api"
$script:pass = 0
$script:fail = 0

# Sends one request with curl.exe and returns the HTTP status code and body.
# (curl.exe is used because Invoke-RestMethod throws errors on 4xx codes.)
function Call($method, $url, $json) {
    $respFile = Join-Path $env:TEMP "resp.json"
    $reqFile  = Join-Path $env:TEMP "req.json"
    $curlArgs = @("-s", "-o", $respFile, "-w", "%{http_code}", "-X", $method)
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

# Builds the JSON for a booking request.
function BookJson($show, $name, $phone, $seats) {
    return (@{ showId = $show; name = $name; phone = $phone; seatIds = @($seats) } | ConvertTo-Json -Compress)
}

# Compares the result with what we expect and prints PASS or FAIL.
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

# ---------- Setup: find a show that has NOT started ----------
$tomorrow = (Get-Date).AddDays(1).ToString("yyyy-MM-dd")
$shows = @(Invoke-RestMethod "$base/theatres/1/shows?date=$tomorrow")
$show  = $shows[0].id
$map   = Invoke-RestMethod "$base/shows/$show/seats"
$ids   = @($map.seats | ForEach-Object { $_.id })
$show2 = @(Invoke-RestMethod "$base/theatres/2/shows?date=$tomorrow")[0].id
$otherTheatreSeat = (Invoke-RestMethod "$base/shows/$show2/seats").seats[0].id
$o = Get-Random -Minimum 0 -Maximum 40   # random offset so reruns rarely clash
$phone = "98765" + (Get-Random -Minimum 10000 -Maximum 99999)
Write-Host "Using show $show (tomorrow, theatre 1), phone $phone, seat offset $o`n"

# ---------- 1. Booking works ----------
$r = Call POST "$base/bookings" (BookJson $show "Asha" $phone @($ids[$o], $ids[$o+1], $ids[$o+2]))
Check "Book 3 seats -> 201" $r 201 "CONFIRMED"
$bookingId = ($r.Body | ConvertFrom-Json).id

# ---------- 2. All-or-nothing ----------
$r = Call POST "$base/bookings" (BookJson $show "Ravi" "9123456780" @($ids[$o+2], $ids[$o+3]))
Check "Overlapping seats -> 409 seat_taken" $r 409 "seat_taken"
$m = Invoke-RestMethod "$base/shows/$show/seats"
$free = -not (($m.seats | Where-Object { $_.id -eq $ids[$o+3] }).booked)
if ($free) { $script:pass++; Write-Host "PASS  No partial booking (the free seat stayed free)" -ForegroundColor Green }
else { $script:fail++; Write-Host "FAIL  Partial booking was created!" -ForegroundColor Red }

# ---------- 3. Validation ----------
Check "5 seats -> 400 (max 4)"       (Call POST "$base/bookings" (BookJson $show "X" $phone @($ids[$o+10],$ids[$o+11],$ids[$o+12],$ids[$o+13],$ids[$o+14]))) 400 "invalid_seats"
Check "0 seats -> 400"               (Call POST "$base/bookings" (BookJson $show "X" $phone @())) 400 "invalid_seats"
Check "Duplicate seat -> 400"        (Call POST "$base/bookings" (BookJson $show "X" $phone @($ids[$o+10],$ids[$o+10]))) 400 "invalid_seats"
Check "Phone with 3 digits -> 400"   (Call POST "$base/bookings" (BookJson $show "X" "123" @($ids[$o+10]))) 400 "invalid_phone"
Check "Phone with letters -> 400"    (Call POST "$base/bookings" (BookJson $show "X" "98765abcde" @($ids[$o+10]))) 400 "invalid_phone"
Check "Empty name -> 400"            (Call POST "$base/bookings" (BookJson $show "  " $phone @($ids[$o+10]))) 400 "invalid_name"
Check "Seat of another theatre -> 400" (Call POST "$base/bookings" (BookJson $show "X" $phone @($otherTheatreSeat))) 400 "invalid_seat"
Check "Show does not exist -> 404"   (Call POST "$base/bookings" (BookJson 999999 "X" $phone @($ids[$o+10]))) 404 "show_not_found"
Check "Malformed JSON -> 400"        (Call POST "$base/bookings" "{not json") 400 "invalid_json"

# ---------- 4. Started show ----------
$started = @(Invoke-RestMethod "$base/theatres/1/shows") | Where-Object { $_.started } | Select-Object -First 1
if ($started) {
    Check "Booking a started show -> 409" (Call POST "$base/bookings" (BookJson $started.id "X" $phone @($ids[$o+10]))) 409 "show_started"
} else { Write-Host "SKIP  No started show today (run this later in the day)" -ForegroundColor Yellow }

# ---------- 5. Lookup ----------
$r = Call GET "$base/bookings?phone=$phone"
Check "Lookup by phone -> 200 with the booking" $r 200 "CONFIRMED"
Check "Lookup of unknown phone -> 200, empty list" (Call GET "$base/bookings?phone=1000000000") 200 "[]"
Check "Lookup with bad phone -> 400" (Call GET "$base/bookings?phone=12") 400 "invalid_phone"

# ---------- 6. Cancellation ----------
Check "Cancel with wrong phone -> 403" (Call POST "$base/bookings/$bookingId/cancel" '{"phone":"1111111111"}') 403 "phone_mismatch"
Check "Cancel with right phone -> 200" (Call POST "$base/bookings/$bookingId/cancel" "{`"phone`":`"$phone`"}") 200 "CANCELLED"
Check "Cancel again -> 409 already_cancelled" (Call POST "$base/bookings/$bookingId/cancel" "{`"phone`":`"$phone`"}") 409 "already_cancelled"
Check "Cancel a booking that does not exist -> 404" (Call POST "$base/bookings/999999/cancel" "{`"phone`":`"$phone`"}") 404 "booking_not_found"

# Cancelled seats must be free again and bookable straight away
$m = Invoke-RestMethod "$base/shows/$show/seats"
$freed = -not (($m.seats | Where-Object { $_.id -eq $ids[$o] }).booked)
if ($freed) { $script:pass++; Write-Host "PASS  Cancelled seat shows as free on the seat map" -ForegroundColor Green }
else { $script:fail++; Write-Host "FAIL  Cancelled seat is still marked booked" -ForegroundColor Red }
Check "Rebook the cancelled seats -> 201" (Call POST "$base/bookings" (BookJson $show "Meena" $phone @($ids[$o], $ids[$o+1], $ids[$o+2]))) 201 "CONFIRMED"

# ---------- 7. Concurrency: 50 simultaneous requests for ONE seat ----------
Push-Location backend
$raceOut = (& go run ./cmd/racetest -show $show -seat $ids[95] -n 50) | Out-String
Pop-Location
Write-Host $raceOut
$res = @{ Code = 200; Body = $raceOut }
Check "Race: exactly one winner (201 -> 1)" $res 200 "201 -> 1"
Check "Race: 49 clean rejections (409 -> 49)" $res 200 "409 -> 49"

Write-Host "`n=============================="
Write-Host "PASSED: $script:pass   FAILED: $script:fail"
Write-Host "=============================="