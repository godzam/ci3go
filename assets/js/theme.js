// Diterapkan sebelum halaman tampil supaya tidak berkedip.
(function () {
	var root = document.documentElement, choice = null;
	try { if (root.getAttribute('data-theme-toggle') === '1') { choice = localStorage.getItem('app-theme'); } } catch (e) { choice = null; }
	if (!choice || choice === 'default') { choice = root.getAttribute('data-theme-default') || 'auto'; }
	var dark = choice === 'dark' || (choice === 'auto' && window.matchMedia('(prefers-color-scheme: dark)').matches);
	root.setAttribute('data-bs-theme', dark ? 'dark' : 'light');
})();
