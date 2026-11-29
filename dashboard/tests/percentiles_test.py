#!/usr/bin/env python3
"""Run against a dashboard serving engine/cmd/mockresults output (synthetic data only)."""
import json
import os
import urllib.parse
from playwright.sync_api import sync_playwright

base = os.getenv('BASE_URL', 'http://127.0.0.1:3000').rstrip('/')
with sync_playwright() as p:
    browser = p.chromium.launch()
    for width in (1440, 390):
        page = browser.new_page(viewport={'width': width, 'height': 900})
        errors = []
        page.on('pageerror', lambda e: errors.append(str(e)))
        for suite, endpoint in [('frameworks', 'plaintext'), ('orms', 'orm_single')]:
            page.goto(f'{base}/{suite}/{endpoint}', wait_until='domcontentloaded')
            page.wait_for_timeout(100)
            headings = page.locator('thead').inner_text().lower()
            for percentile in ('p50', 'p90', 'p99'):
                assert percentile in headings, (suite, percentile, headings)
            page.goto(f'{base}/compare/{suite}', wait_until='domcontentloaded')
            page.wait_for_timeout(100)
            raw = page.locator('#c-latency').get_attribute('data-payload')
            data = json.loads(urllib.parse.unquote(raw))
            labels = [group['label'] for group in data['groups']]
            assert labels == ['p50', 'p90', 'p95', 'p99'], labels
            assert not errors, errors
            print('PASS', width, suite, 'p50/p90/p99 table and combined percentile chart')
        page.close()
    browser.close()
