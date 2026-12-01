# راهنمای اعمال patch و اجرای Benchmark

## ۱) اعمال patch

فایل `performance-8cpu-16gb.patch` را در ریشهٔ پروژهٔ اصلی قرار دهید و از همان مسیر اجرا کنید:

```bash
git apply --check performance-8cpu-16gb.patch
git apply performance-8cpu-16gb.patch
```

در ویندوز نیز همین دستور با Git Bash یا ترمینال دارای Git قابل اجراست:

```powershell
git apply --check .\performance-8cpu-16gb.patch
git apply .\performance-8cpu-16gb.patch
```

اسکریپت‌ها پس از اعمال patch در مسیر `scripts/` قرار می‌گیرند. تغییرات موردنیاز `.env` نیز داخل patch است و مقدار `BENCH_API_TOKEN` را تغییر نمی‌دهد.

## ۲) تنظیم Docker Engine

Docker Desktop یا VM میزبان باید حداقل **۸ CPU منطقی و ۱۶ GiB RAM** به Docker Engine ارائه کند. فقط تغییر سقف کانتینرها کافی نیست؛ اسکریپت‌ها و خود engine این ظرفیت گزارش‌شده را بررسی می‌کنند.

مقادیر اصلی در `.env`:

```dotenv
BENCH_SUT_CPUS=8
BENCH_SUT_CPUSET=
BENCH_LOADGEN_CPUSET=
BENCH_SUT_MEMORY=16g
```

CPUSet عمداً خالی است تا از ارجاع به شناسه‌های CPU نامعتبر جلوگیری شود. در صورت pinning دستی، شناسه‌های قابل استفاده در Docker Engine را بررسی کنید و CPUهای load generator و SUT را overlap ندهید. توجه کنید سقف ۸ CPU و ۱۶GiB رزرو سخت‌افزاری نیست؛ تمام کانتینرها منابع واقعی میزبان را به اشتراک می‌گذارند.

## ۳) سه دستور مستقل

### پاک‌سازی کامل

Linux/macOS:

```bash
./scripts/clean-all.sh
```

Windows:

```bat
scripts\clean-all.bat
```

این دستور کانتینرها، networkها، imageهای Compose و volumeهای `bench-data` و `bench-results` را حذف می‌کند؛ تاریخچه و نتایج ذخیره‌شده در این volumeها از دست می‌روند. برای اجرای بدون prompt از `-y` استفاده کنید. دستور از `docker system prune` عمومی استفاده نمی‌کند.

### اجرای پارشیال

Linux/macOS:

```bash
./scripts/run-partial.sh
```

Windows:

```bat
scripts\run-partial.bat
```

حالت partial فقط implementationهای تغییرکرده و سنجش‌های ناقص/ناموجود را طبق fingerprint فعلی دوباره اجرا می‌کند. آرگومان‌های اضافی را می‌توان بعد از نام اسکریپت به runner پاس داد.

### اجرای فول

Linux/macOS:

```bash
./scripts/run-full.sh
```

Windows:

```bat
scripts\run-full.bat
```

حالت full همهٔ implementationهای انتخاب‌شده را دوباره benchmark می‌کند و به نتایج قبلی برای skip کردن سنجش‌ها تکیه نمی‌کند.

## نکتهٔ مهم

در هر دو حالت partial و full، Postgres با Compose بالا می‌آید و پس از پایان command متوقف می‌شود. اسکریپت‌ها منابع Docker، Compose v2، Buildx و صحت پیکربندی Compose را قبل از benchmark بررسی می‌کنند.

برای جزییات ایرادهای اصلاح‌شده و محدودیت آزمون‌ها، فایل `AUDIT-REPORT-FA.md` را بخوانید.
