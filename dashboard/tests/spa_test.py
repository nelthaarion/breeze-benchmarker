#!/usr/bin/env python3
"""SPA regressions against a running dashboard with mockresults data.
BASE_URL=http://127.0.0.1:3000 python dashboard/tests/spa_test.py
Requires playwright + its Chromium browser. No document may reload during navigation.
"""
import os
from playwright.sync_api import sync_playwright

BASE = os.getenv('BASE_URL', 'http://127.0.0.1:3000').rstrip('/')

with sync_playwright() as p:
    browser = p.chromium.launch(headless=True)
    for width, scheme in [(1440, 'light'), (1440, 'dark'), (390, 'light'), (390, 'dark')]:
        context = browser.new_context(viewport={'width': width, 'height': 900}, color_scheme=scheme, reduced_motion='reduce')
        page = context.new_page()
        errors, documents, partials = [], [], []
        page.on('pageerror', lambda e: errors.append(str(e)))
        page.on('request', lambda r: documents.append(r.url) if r.is_navigation_request() else None)
        page.on('request', lambda r: partials.append(r.url) if r.headers.get('x-breeze-partial') == 'true' else None)
        page.goto(BASE + '/', wait_until='domcontentloaded')
        page.evaluate('window.__spaSentinel = "unchanged"')
        original_documents = len(documents)
        # Exercise a real navigation link and the mobile menu, not just synthetic anchors.
        if width < 600:
            page.locator('.burger').click()
        page.locator('a[data-nav="/frameworks"]').click()
        page.wait_for_url(BASE + '/frameworks')
        page.wait_for_timeout(150)
        assert page.evaluate('window.__spaSentinel') == 'unchanged'
        assert len(documents) == original_documents
        assert page.locator('a[data-nav="/frameworks"]').get_attribute('aria-current') == 'page'
        if width < 600:
            assert page.locator('.burger').get_attribute('aria-expanded') == 'false'
        # A synthetic anchor uses the exact same delegated click path as links in the UI,
        # and avoids the mobile menu obscuring the navigation bar.
        def click(href):
            page.evaluate('''href => { const a = document.createElement('a');
                a.href = href; a.textContent = 'SPA test'; document.body.append(a); a.click(); a.remove(); }''', href)
            page.wait_for_url(BASE + href)
            page.wait_for_function('!document.body.classList.contains("breeze-loading")')
            page.wait_for_timeout(100)
            assert page.evaluate('window.__spaSentinel') == 'unchanged', 'document reloaded: ' + href
            assert len(documents) == original_documents, documents
            assert page.locator('#breeze-app h1').count() == 1, 'missing or nested fragment: ' + href
        for path in ['/frameworks', '/frameworks/plaintext', '/orms', '/compare/frameworks', '/integrity', '/history', '/about']:
            click(path)
        assert page.title() == page.evaluate('breeze.data().Title + " · Benchmarks"'), 'title did not update'
        page.go_back(wait_until='commit')
        page.wait_for_url(BASE + '/history')
        page.wait_for_timeout(200)
        assert page.evaluate('window.__spaSentinel') == 'unchanged'
        page.go_forward(wait_until='commit')
        page.wait_for_url(BASE + '/about')
        click('/compare/frameworks')
        picker = page.locator('.combo .opt').first
        if picker.count():
            # Exercise a real button-styled link, including its query string.
            href = picker.get_attribute('href')
            picker.evaluate("a => a.closest('details').open = true")
            picker.click()
            page.wait_for_url(BASE + href)
            page.wait_for_timeout(150)
            assert page.evaluate('window.__spaSentinel') == 'unchanged'
            assert len(documents) == original_documents
            assert '?' in page.url
        # Identical and same-path hash links must not hard-reload or add duplicate routes.
        click('/frameworks')
        click('/frameworks')
        page.evaluate('''() => { const a=document.createElement('a');a.href='/frameworks#breeze-app';document.body.append(a);a.click();a.remove(); }''')
        page.wait_for_timeout(100)
        assert page.evaluate('window.__spaSentinel') == 'unchanged'
        assert len(documents) == original_documents
        search = page.locator('input[data-filter]').first
        if search.count():
            search.fill('gin')
            search.press('Enter')
            page.wait_for_timeout(250)
            assert page.evaluate('window.__spaSentinel') == 'unchanged'
        page.locator('[data-theme-toggle]').click()
        assert page.evaluate('window.__spaSentinel') == 'unchanged'
        # Modifier clicks must bypass Breeze's otherwise unconditional delegated handler.
        prevented = page.evaluate('''() => { const a=document.createElement('a'); a.href='/orms';
            document.body.append(a); const e=new MouseEvent('click',{bubbles:true,cancelable:true,ctrlKey:true});
            a.dispatchEvent(e); a.remove(); return e.defaultPrevented; }''')
        assert not prevented, 'Ctrl-click was intercepted'
        assert partials, 'no Breeze partial requests made'
        assert not errors, errors
        print('PASS', width, scheme, 'partial requests:', len(partials))
        context.close()
    browser.close()
