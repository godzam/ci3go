// Perilaku kecil khusus ci3go.
(function () {
	'use strict';
	// <select data-submit> langsung mengirim form
	document.addEventListener('change', function (e) {
		if (e.target.matches('[data-submit]') && e.target.form) { e.target.form.submit(); }
	});
})();
