# تغییرات این نسخه

1. ۴۰ فریم‌ورک برتر https://web-frameworks-benchmark.netlify.app/result (رتبه‌بندی requests/s در concurrency=64، بدون Breeze که از قبل وجود داشت) در `frameworks/<language>/<name>/` اضافه شد؛ برای هر زبان جدید یک `_platform` (Dockerfile + language.yaml) مثل Go و Node ساخته شد.
2. تعداد round ها از ۳ به ۲ کاهش یافت (`engine/internal/model/model.go`).
3. زمان هر run از ۲۰ به ۱۵ ثانیه کاهش یافت (همان‌جا).
4. `/concurrent` از engine (spec و تست‌ها)، قرارداد، README ها و تمام فریم‌ورک‌های قبلی حذف شد؛ همه‌ی فریم‌ورک‌های جدید فقط ۷ مسیر دارند.
5. تمام imageهای زبان‌ها از نسخه‌های کم‌حجم (alpine / slim / static / scratch / jlink JRE) استفاده می‌کنند.
6. `orms/go/breezeorm` با BreezeORM و `pgxadapter` اضافه شد.

نکته: در محیط ساخت این نسخه Docker و toolchain زبان‌ها در دسترس نبود؛ قبل از اجرای کامل برای هر فریم‌ورک جدید `make verify KIND=framework LANGUAGE=<lang> DIR=<dir>` را اجرا کنید.
