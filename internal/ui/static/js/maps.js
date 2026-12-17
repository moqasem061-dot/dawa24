/* ==========================================================================
   DAWA 24 — INTERACTIVE MAP & LEAFLET MODULE (maps.js)
   Coordinate picker, reverse geocoding, radius preview & address locator
   ========================================================================== */

// Leaflet is loaded on demand, not in the document head.
//
// It was previously requested by every page in the platform -- roughly 200 KB
// of CSS, JavaScript and marker images -- for the two screens that draw a map.
// ensureLeaflet injects it the first time a map element is actually present and
// resolves immediately on every call after that.
let leafletPromise = null;
let mapTileRecoveryInstalled = false;
function installMapTileRecovery() {
  if (mapTileRecoveryInstalled) return;
  mapTileRecoveryInstalled = true;
  L.TileLayer.addInitHook(function () {
    const layer = this;
    let notice;
    function clearNotice() {
      if (notice) notice.remove();
      notice = null;
    }
    layer.on('tileerror', function () {
      if (!layer._map || notice) return;
      const english = document.documentElement.lang === 'en';
      notice = L.control({ position: 'bottomleft' });
      notice.onAdd = function () {
        const panel = L.DomUtil.create('div', 'map-load-status');
        panel.setAttribute('role', 'status');
        panel.textContent = english ? 'Map tiles could not load. Check your connection.' : 'تعذر تحميل الخريطة. تحقق من اتصال الإنترنت.';
        const retry = document.createElement('button');
        retry.type = 'button';
        retry.className = 'btn btn-secondary btn-sm';
        retry.textContent = english ? 'Retry' : 'إعادة المحاولة';
        retry.addEventListener('click', function () { clearNotice(); layer.redraw(); });
        panel.appendChild(retry);
        L.DomEvent.disableClickPropagation(panel);
        return panel;
      };
      notice.addTo(layer._map);
    });
    layer.on('load', function () {
      if (Object.values(layer._tiles).some(tile => tile.el.naturalWidth > 0)) clearNotice();
    });
    layer.on('remove', clearNotice);
  });
}
function leafletStyles() {
  let css = document.querySelector('link[data-leaflet-css]');
  if (css && css.sheet) return Promise.resolve();
  return new Promise(function (resolve, reject) {
    if (!css) {
      css = document.createElement('link');
      css.rel = 'stylesheet';
      css.href = '/static/vendor/leaflet/leaflet.css';
      css.setAttribute('data-leaflet-css', '');
      css.setAttribute('data-clarity-unmask', 'true');
    }
    css.addEventListener('load', resolve, { once: true });
    css.addEventListener('error', function () {
      css.remove();
      reject(new Error('leaflet CSS failed to load'));
    }, { once: true });
    if (!css.isConnected) document.head.appendChild(css);
  });
}

function leafletScript() {
  if (typeof L !== 'undefined') return Promise.resolve();
  return new Promise(function (resolve, reject) {
    const script = document.createElement('script');
    script.src = '/static/vendor/leaflet/leaflet.js';
    script.onload = resolve;
    script.onerror = function () {
      script.remove();
      reject(new Error('leaflet failed to load'));
    };
    document.head.appendChild(script);
  });
}

function ensureLeaflet() {
  if (leafletPromise) return leafletPromise;
  leafletPromise = Promise.all([leafletStyles(), leafletScript()]).then(function () {
    installMapTileRecovery();
  }).catch(function (error) {
    leafletPromise = null;
    throw error;
  });
  return leafletPromise;
}

/* --------------------------------------------------------------------------
   Standalone helpers.

   registration.js ships richer copies of these for the onboarding flow and,
   when it is on the page, its definitions win (it loads after this file).
   Everywhere else -- branch forms, admin cities, offer locations -- this file
   is the only map code loaded, so it must be able to reverse-geocode and sync
   the governorate dropdowns on its own.
   -------------------------------------------------------------------------- */
if (typeof window.DAWA_EGYPT_CITY_COORDS === 'undefined') {
  window.DAWA_EGYPT_CITY_COORDS = [
    { name: 'القاهرة', lat: 30.0444, lon: 31.2357 },
    { name: 'الجيزة', lat: 30.0131, lon: 31.2089 },
    { name: 'الإسكندرية', lat: 31.2001, lon: 29.9187 },
    { name: 'الدقهلية', lat: 31.0379, lon: 31.3815 },
    { name: 'البحر الأحمر', lat: 27.2579, lon: 33.8116 },
    { name: 'البحيرة', lat: 31.0349, lon: 30.4682 },
    { name: 'الفيوم', lat: 29.3084, lon: 30.8428 },
    { name: 'الغربية', lat: 30.7865, lon: 31.0004 },
    { name: 'الإسماعيلية', lat: 30.5965, lon: 32.2715 },
    { name: 'المنوفية', lat: 30.5972, lon: 30.9876 },
    { name: 'المنيا', lat: 28.1099, lon: 30.7503 },
    { name: 'القليوبية', lat: 30.4591, lon: 31.1786 },
    { name: 'الوادي الجديد', lat: 25.4514, lon: 30.5464 },
    { name: 'السويس', lat: 29.9668, lon: 32.5498 },
    { name: 'أسوان', lat: 24.0889, lon: 32.8998 },
    { name: 'أسيوط', lat: 27.1809, lon: 31.1837 },
    { name: 'بني سويف', lat: 29.0661, lon: 31.0994 },
    { name: 'بورسعيد', lat: 31.2653, lon: 32.3019 },
    { name: 'دمياط', lat: 31.4175, lon: 31.8144 },
    { name: 'الشرقية', lat: 30.5765, lon: 31.5041 },
    { name: 'جنوب سيناء', lat: 28.9712, lon: 33.6176 },
    { name: 'كفر الشيخ', lat: 31.1107, lon: 30.9388 },
    { name: 'مطروح', lat: 31.3543, lon: 27.2373 },
    { name: 'الأقصر', lat: 25.6872, lon: 32.6396 },
    { name: 'قنا', lat: 26.1551, lon: 32.7160 },
    { name: 'شمال سيناء', lat: 31.1316, lon: 33.8033 },
    { name: 'سوهاج', lat: 26.5569, lon: 31.6948 }
  ];
}

if (typeof window.syncCityDropdownsWithCoordinates === 'undefined') {
  window.syncCityDropdownsWithCoordinates = function (lat, lon) {
    let closest = null;
    let minDist = Infinity;
    (window.DAWA_EGYPT_CITY_COORDS || []).forEach(function (c) {
      const d = Math.hypot(lat - c.lat, lon - c.lon);
      if (d < minDist) { minDist = d; closest = c; }
    });

    document.querySelectorAll('[data-city-selector], [data-map-city]').forEach(function (selectEl) {
      if (!selectEl.options) return;
      let bestOpt = null;
      let minOptDist = Infinity;
      for (let i = 0; i < selectEl.options.length; i++) {
        const opt = selectEl.options[i];
        if (!opt.value) continue;
        let oLat = parseFloat(opt.dataset.lat);
        let oLon = parseFloat(opt.dataset.lng || opt.dataset.lon);
        if (isNaN(oLat) || isNaN(oLon)) {
          const parts = String(opt.value).split(',').map(function (v) { return parseFloat(v.trim()); });
          oLat = parts[0]; oLon = parts[1];
        }
        if (!isNaN(oLat) && !isNaN(oLon)) {
          const d = Math.hypot(lat - oLat, lon - oLon);
          if (d < minOptDist) { minOptDist = d; bestOpt = opt; }
        }
      }
      if (bestOpt && minOptDist < 0.45) {
        selectEl.value = bestOpt.value;
        const cityId = bestOpt.dataset.cityId || bestOpt.value;
        if (cityId) {
          document.querySelectorAll('[data-map-city-id], input[name="branch_city_id"], input[name="city_id"]').forEach(function (hi) {
            hi.value = cityId;
          });
          if (typeof window.dawaComboboxSet === 'function') {
            const label = bestOpt.dataset.nameAr || bestOpt.textContent.trim();
            window.dawaComboboxSet('city_id', cityId, label);
            window.dawaComboboxSet('branch_city_id', cityId, label);
          }
        }
      }
    });

    // Also check if any combobox 'city_id' exists and coordinates map is available in DOM
    if (typeof window.dawaComboboxSet === 'function') {
      const cb = window.dawaComboboxRegistry && (window.dawaComboboxRegistry['city_id'] || window.dawaComboboxRegistry['branch_city_id']);
      if (cb) {
        const coordsScript = document.getElementById('reg-cities-coords') || document.getElementById('customer-branch-cities-coords') || document.getElementById('vendor-branch-cities-coords') || document.getElementById('admin-branch-cities-coords');
        if (coordsScript) {
          try {
            const raw = coordsScript.getAttribute('data-coords') || coordsScript.textContent || '{}';
            const coords = JSON.parse(raw);
            let closestCityId = null;
            let closestGovId = null;
            let minDistance = Infinity;
            for (const [cId, pos] of Object.entries(coords)) {
              if (Array.isArray(pos) && pos.length >= 2) {
                const dist = Math.hypot(lat - pos[0], lon - pos[1]);
                if (dist < minDistance) {
                  minDistance = dist;
                  closestCityId = cId;
                  closestGovId = pos[2] || null;
                }
              }
            }
            if (closestCityId && minDistance < 0.35) {
              if (closestGovId) {
                window.dawaComboboxSet('branch_governorate_id', String(closestGovId));
              }
              window.dawaComboboxSet(cb.name, closestCityId);
            }
          } catch(e) {}
        }
      }
    }

    return closest;
  };
}

(function () {
  let timer;
  let request;
  let revision = 0;
  const messages = {
    ar: { loading: 'جلب تفاصيل العنوان...', review: 'راجع العنوان وأضف رقم المبنى والدور وأقرب علامة مميزة قبل المتابعة.', failed: 'تعذر جلب العنوان. أدخل الشارع ورقم المبنى والعلامة المميزة يدوياً.' },
    en: { loading: 'Loading address details...', review: 'Review the address and add the building number, floor and nearest landmark before continuing.', failed: 'Address lookup failed. Enter the street, building number and landmark manually.' }
  };

  window.dawaDetailedAddress = function (response, lang) {
    const address = response.address || {};
    const street = [address.house_number, address.road || address.street || address.pedestrian].filter(Boolean).join(' ');
    const parts = [address.building, street, address.neighbourhood, address.quarter,
      address.suburb, address.city_district || address.borough,
      address.city || address.town || address.village, address.county,
      address.state_district, address.state, address.postcode, address.country];
    const unique = [...new Set(parts.filter(part => typeof part === 'string' && part.trim()).map(part => part.trim()))];
    return unique.length ? unique.join(lang === 'en' ? ', ' : '، ') : (response.display_name || '');
  };

  window.fetchDetailedAddressFromCoords = function (lat, lon, source) {
    if (!Number.isFinite(Number(lat)) || !Number.isFinite(Number(lon)) || Math.abs(Number(lat)) > 90 || Math.abs(Number(lon)) > 180) return;
    clearTimeout(timer);
    if (request) request.abort();
    const currentRevision = ++revision;
    const scope = source?.closest('form') || document;
    const inputs = [...scope.querySelectorAll('#reg-address, input[name="address"], input[name="branch_address"], [data-map-address], textarea[name="address"]')];
    const original = inputs.map(input => input.value);
    // Choosing another location explicitly requests a new address. Only edits
    // made after this lookup starts should prevent its response replacing text.
    inputs.forEach(input => { delete input.dataset.manualEdited; });
    timer = setTimeout(async function () {
      if (!inputs.length) return;
      const lang = document.documentElement.lang === 'en' ? 'en' : 'ar';
      const hint = scope.querySelector('#reg-address-hint, [data-address-hint]');
      if (hint) hint.textContent = messages[lang].loading;
      request = new AbortController();
      try {
        const params = new URLSearchParams({ format: 'jsonv2', lat, lon, zoom: '18', addressdetails: '1', layer: 'address', 'accept-language': lang });
        const response = await fetch('https://nominatim.openstreetmap.org/reverse?' + params, { signal: request.signal, headers: { Accept: 'application/json' } });
        if (!response.ok) throw new Error('Address lookup: ' + response.status);
        const fullAddress = window.dawaDetailedAddress(await response.json(), lang);
        if (currentRevision !== revision) return;
        if (!fullAddress) throw new Error('No address found');
        inputs.forEach(function (input, index) {
          if (!input.isConnected || input.value !== original[index] || input.dataset.manualEdited === 'true') return;
          input.value = fullAddress;
          input.dataset.autoAddress = fullAddress;
          input.dispatchEvent(new Event('input', { bubbles: true }));
          input.dispatchEvent(new Event('change', { bubbles: true }));
        });
        if (hint) hint.textContent = messages[lang].review;
      } catch (error) {
        if (error.name !== 'AbortError' && currentRevision === revision && hint) hint.textContent = messages[lang].failed;
      }
    }, 1000);
  };
})();

let isMapSyncingCity = false;
window.syncCityDropdownsWithCoordinates = function (lat, lon) {
  if (isMapSyncingCity) return null;
  const coordsEl = document.getElementById('reg-cities-coords') ||
                   document.getElementById('customer-branch-cities-coords') ||
                   document.getElementById('vendor-branch-cities-coords') ||
                   document.getElementById('admin-branch-cities-coords') ||
                   document.querySelector('script[id$="-cities-coords"]');

  let closestCityId = null;
  let closestGovId = null;
  let minDist = Infinity;

  if (coordsEl) {
    try {
      const rawText = coordsEl.getAttribute('data-coords') || coordsEl.textContent || '{}';
      const coords = JSON.parse(rawText);
      for (const [cId, pos] of Object.entries(coords)) {
        if (Array.isArray(pos) && pos.length >= 2) {
          const d = Math.hypot(lat - pos[0], lon - pos[1]);
          if (d < minDist) {
            minDist = d;
            closestCityId = cId;
            closestGovId = pos[2] ? String(pos[2]) : null;
          }
        }
      }
    } catch (e) {
      console.warn('syncCityDropdownsWithCoordinates parse error:', e);
    }
  }

  if (closestCityId && minDist < 0.65) {
    isMapSyncingCity = true;
    try {
      // Sync native inputs
      document.querySelectorAll('input[name="city_id"], input[name="branch_city_id"], [data-map-city-id]').forEach(function (hi) {
        hi.value = closestCityId;
        hi.dispatchEvent(new Event('input', { bubbles: true }));
        hi.dispatchEvent(new Event('change', { bubbles: true }));
      });
      if (closestGovId) {
        document.querySelectorAll('input[name="governorate_id"], input[name="branch_governorate_id"]').forEach(function (hi) {
          hi.value = closestGovId;
          hi.dispatchEvent(new Event('input', { bubbles: true }));
          hi.dispatchEvent(new Event('change', { bubbles: true }));
        });
      }

      // Sync comboboxes via window.dawaComboboxSet
      if (typeof window.dawaComboboxSet === 'function') {
        if (closestGovId && typeof window.dawaComboboxValue === 'function' && window.dawaComboboxValue('governorate_id') !== closestGovId) {
          window.dawaComboboxSet('branch_governorate_id', closestGovId);
          window.dawaComboboxSet('governorate_id', closestGovId);
        }
        if (closestCityId && typeof window.dawaComboboxValue === 'function' && window.dawaComboboxValue('city_id') !== closestCityId) {
          window.dawaComboboxSet('branch_city_id', closestCityId);
          window.dawaComboboxSet('city_id', closestCityId);
        }
      }
    } finally {
      setTimeout(function () { isMapSyncingCity = false; }, 250);
    }
  }
  return { cityId: closestCityId, govId: closestGovId };
};

// Universal Leaflet & Interactive Map Engine
/* --------------------------------------------------------------------------
   Shared location helpers (map pickers, locate button, Google Maps links).
   -------------------------------------------------------------------------- */
function dawaToast(message, kind) {
  if (typeof window.showToast === 'function') {
    window.showToast(message, kind || 'info');
  } else {
    console.warn('[location]', message);
  }
}

// Egypt's bounding box with a margin. Used to warn, never to refuse.
window.dawaInEgypt = function (lat, lon) {
  return lat >= 21.5 && lat <= 32.0 && lon >= 24.5 && lon <= 37.2;
};

// Mirrors internal/shared/mapsurl.Coordinates: the pin (!3d!4d) beats an
// explicit query, which beats the viewport (@lat,lng). Arabic-Indic digits and
// the Arabic comma are accepted. Returns [lat, lon] or null.
window.dawaParseMapsCoords = function (text) {
  if (!text) return null;
  let t = String(text).trim();
  for (let i = 0; i < 2; i++) {
    try { t = decodeURIComponent(t.replace(/\+/g, ' ')); } catch (_) { break; }
  }
  t = t.replace(/[\u0660-\u0669]/g, (d) => String(d.charCodeAt(0) - 0x0660))
       .replace(/[\u06F0-\u06F9]/g, (d) => String(d.charCodeAt(0) - 0x06F0))
       .replace(/\u066B/g, '.');
  const n = '([-+]?\\d{1,3}\\.\\d+)';
  const patterns = [
    new RegExp('!3d' + n + '!4d' + n),
    new RegExp('[?&](?:q|query|ll|sll|center|destination|daddr|saddr|cbll|viewpoint)=(?:loc:)?\\s*' + n + '\\s*,\\s*' + n, 'i'),
    new RegExp('/(?:place|search|dir)/(?:[^/?#]*/)*?' + n + ',\\s*\\+?' + n),
    new RegExp('@' + n + ',' + n),
    new RegExp('^\\s*' + n + '\\s*[,\u060C]\\s*' + n + '\\s*$'),
  ];
  for (const re of patterns) {
    const m = t.match(re);
    if (m) {
      const lat = parseFloat(m[1]);
      const lon = parseFloat(m[2]);
      if (!isNaN(lat) && !isNaN(lon) && Math.abs(lat) <= 90 && Math.abs(lon) <= 180 && !(lat === 0 && lon === 0)) {
        return [lat, lon];
      }
    }
  }
  const dms = t.match(/(\d{1,3})°\s*(\d{1,2})['′]\s*(\d{1,2}(?:\.\d+)?)["″]?\s*([NS])[\s,]+(\d{1,3})°\s*(\d{1,2})['′]\s*(\d{1,2}(?:\.\d+)?)["″]?\s*([EW])/);
  if (dms) {
    const conv = (d, mi, sec, h) => { let v = +d + mi / 60 + sec / 3600; return (h === 'S' || h === 'W') ? -v : v; };
    return [conv(dms[1], dms[2], dms[3], dms[4]), conv(dms[5], dms[6], dms[7], dms[8])];
  }
  return null;
};

function initMapPickers() {
  const containers = document.querySelectorAll('[data-map-picker]');
  if (!containers.length) return;

  if (typeof L === 'undefined' || !document.querySelector('link[data-leaflet-css]')?.sheet) {
    ensureLeaflet().then(initMapPickers).catch(function (err) {
      // A map that cannot load says so, rather than leaving an empty box.
      containers.forEach(function (container) {
        if (container.dataset.mapInitialized === 'true') return;
        container.setAttribute('data-map-failed', 'true');
      });
      console.error('map picker:', err);
    });
    return;
  }

  containers.forEach((container) => {
    if (container.dataset.mapInitialized === 'true') return;

    const canvas = container.querySelector('.map-canvas, .map-container, [data-map-canvas], .leaflet-map-canvas') || container;
    if (!canvas) return;

    const parentScope = container.closest('form') || container.closest('.modal-card') || container.closest('.glass-panel') || container.closest('.card') || document;
    const latInput = container.querySelector('[data-map-lat], [data-map-input="lat"], input[name="latitude"], input[name="branch_lat"], input[name="city_lat"], input[name="gov_lat"]') || parentScope.querySelector('[data-map-input="lat"], input[name="latitude"], input[name="branch_lat"], input[name="city_lat"], input[name="gov_lat"]');
    const lonInput = container.querySelector('[data-map-lon], [data-map-input="lon"], input[name="longitude"], input[name="branch_lon"], input[name="city_lon"], input[name="gov_lon"]') || parentScope.querySelector('[data-map-input="lon"], input[name="longitude"], input[name="branch_lon"], input[name="city_lon"], input[name="gov_lon"]');
    const radiusInput = container.querySelector('[data-map-radius], [data-map-input="radius"], input[name="radius"], input[name="coverage_radius_meters"], input[name="gov_coverage_radius_meters"]') || parentScope.querySelector('[data-map-radius], [data-map-input="radius"], input[name="radius"], input[name="coverage_radius_meters"], input[name="gov_coverage_radius_meters"]');
    const gmapsInput = container.querySelector('[data-map-google-url], [data-map-input="google_url"], input[name="google_maps_url"], input[name="branch_google_maps_url"]') || parentScope.querySelector('[data-map-input="google_url"], input[name="google_maps_url"], input[name="branch_google_maps_url"]');
    const badge = container.querySelector('[data-map-badge], [data-map-coords-badge]') || parentScope.querySelector('[data-map-coords-badge]');
    const gmapsLinks = container.querySelectorAll('[data-google-maps-link]');
    const citySelect = container.querySelector('[data-city-selector], [data-map-city], select[name="city_id"], select[name="governorate_id"]') || parentScope.querySelector('[data-map-city], select[name="governorate_id"]');
    // The "my location" button is bound once, globally, at the foot of this
    // file. It used to be resolved here — a single element per map, looked up
    // when the map initialised — which meant a button rendered later (inside a
    // modal, an Alpine template) never got a listener, and a page with four
    // pickers could bind the first button to the wrong map.

    let initialLat = parseFloat(canvas.dataset.lat || container.dataset.defaultLat || (latInput ? latInput.value : '30.0444')) || 30.0444;
    let initialLon = parseFloat(canvas.dataset.lon || container.dataset.defaultLon || (lonInput ? lonInput.value : '31.2357')) || 31.2357;
    let initialRadius = parseInt(canvas.dataset.radius || container.dataset.defaultRadius || (radiusInput ? radiusInput.value : '1000'), 10) || 1000;

    // Initialize Leaflet Map
    const map = L.map(canvas, {
      center: [initialLat, initialLon],
      zoom: 13,
      zoomControl: true,
      scrollWheelZoom: true,
    });

    L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
      maxZoom: 19,
      attribution: '© OpenStreetMap contributors'
    }).addTo(map);

    container.dataset.mapInitialized = 'true';
    canvas._leaflet_map = map;
    container._leaflet_map = map;

     // Auto resize observer on canvas container with debounce and loop guard
    if (window.ResizeObserver) {
      let lastW = canvas.clientWidth;
      let lastH = canvas.clientHeight;
      let roTimer = null;
      const ro = new ResizeObserver(() => {
        if (canvas.clientWidth === lastW && canvas.clientHeight === lastH) return;
        lastW = canvas.clientWidth;
        lastH = canvas.clientHeight;
        if (roTimer) return;
        roTimer = requestAnimationFrame(() => {
          roTimer = null;
          if (map) map.invalidateSize();
        });
      });
      ro.observe(canvas);
    }
    if (window.IntersectionObserver) {
      const io = new IntersectionObserver((entries) => {
        entries.forEach((entry) => {
          if (entry.isIntersecting) {
            requestAnimationFrame(() => {
              if (map) map.invalidateSize();
            });
          }
        });
      });
      io.observe(canvas);
    }
    setTimeout(() => { if (map) map.invalidateSize(); }, 200);

    // Custom pulse marker icon (matches Laravel reference)
    const customIcon = L.divIcon({
      className: 'custom-map-pin',
      html: '<div class="map-pin-pulse"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 10c0 6-8 12-8 12s-8-6-8-12a8 8 0 0 1 16 0Z"/><circle cx="12" cy="10" r="3"/></svg></div>',
      iconSize: [36, 36],
      iconAnchor: [18, 18],
    });

    const marker = L.marker([initialLat, initialLon], {
      draggable: true,
      icon: customIcon,
    }).addTo(map);

    let circle = null;
    if (radiusInput || canvas.dataset.radius || container.dataset.defaultRadius) {
      circle = L.circle([initialLat, initialLon], {
        radius: initialRadius,
        color: '#0ea5e9',
        fillColor: '#0ea5e9',
        fillOpacity: 0.18,
        weight: 2,
      }).addTo(map);
    }
    canvas._leaflet_circle = circle;
    container._leaflet_circle = circle;

    let isInternalUpdating = false;
    function updateCoordinates(lat, lon, zoom = null, userAction = false, radius = null) {
      if (isInternalUpdating) return;
      isInternalUpdating = true;
      try {
        const fixedLat = parseFloat(Number(lat).toFixed(6));
        const fixedLon = parseFloat(Number(lon).toFixed(6));

        if (isNaN(fixedLat) || isNaN(fixedLon)) return;

        marker.setLatLng([fixedLat, fixedLon]);

        let targetRadius = (radius !== null && radius !== undefined) ? parseInt(radius, 10) : null;
        if ((isNaN(targetRadius) || targetRadius <= 0) && radiusInput) {
          const rVal = parseInt(radiusInput.value, 10);
          if (!isNaN(rVal) && rVal > 0) targetRadius = rVal;
        }

        if (targetRadius && targetRadius > 0) {
          if (!circle) {
            circle = L.circle([fixedLat, fixedLon], {
              radius: targetRadius,
              color: '#0ea5e9',
              fillColor: '#0ea5e9',
              fillOpacity: 0.18,
              weight: 2,
            }).addTo(map);
            canvas._leaflet_circle = circle;
            container._leaflet_circle = circle;
          } else {
            circle.setLatLng([fixedLat, fixedLon]);
            circle.setRadius(targetRadius);
          }
          if (radiusInput && parseInt(radiusInput.value, 10) !== targetRadius) {
            radiusInput.value = targetRadius;
          }
        } else if (circle) {
          circle.setLatLng([fixedLat, fixedLon]);
        }

        if (targetRadius && circle && (zoom === null || radius !== null)) {
          map.fitBounds(circle.getBounds(), { padding: [25, 25], maxZoom: 15 });
        } else if (zoom !== null) {
          map.setView([fixedLat, fixedLon], zoom, { animate: false });
        } else {
          map.panTo([fixedLat, fixedLon], { animate: false });
        }

        if (latInput && parseFloat(latInput.value) !== fixedLat) {
          latInput.value = fixedLat.toFixed(6);
        }
        if (lonInput && parseFloat(lonInput.value) !== fixedLon) {
          lonInput.value = fixedLon.toFixed(6);
        }

        window.dispatchEvent(new CustomEvent('dawa-coords-change', {
          detail: {
            lat: fixedLat,
            lon: fixedLon,
            radius: targetRadius,
            targetId: container.id || '',
            container: container,
            userAction: userAction
          }
        }));

        const gmapsUrl = `https://www.google.com/maps?q=${fixedLat},${fixedLon}`;
        if (gmapsInput) gmapsInput.value = gmapsUrl;
        gmapsLinks.forEach((link) => { link.href = gmapsUrl; });
        if (badge) badge.textContent = `${fixedLat.toFixed(4)}, ${fixedLon.toFixed(4)}`;

        // Only sync city selector or reverse geocode if triggered by user action
        if (userAction) {
          if (typeof window.syncCityDropdownsWithCoordinates === 'function') {
            window.syncCityDropdownsWithCoordinates(fixedLat, fixedLon);
          }
          if (typeof window.fetchDetailedAddressFromCoords === 'function') {
            window.fetchDetailedAddressFromCoords(fixedLat, fixedLon, container);
          }
        }
      } finally {
        isInternalUpdating = false;
      }
    }

    container._updateCoords = updateCoordinates;
    canvas._updateCoords = updateCoordinates;

    // If there were pending coordinates set before initialization, apply them now
    if (container._pendingCoords) {
      const p = container._pendingCoords;
      delete container._pendingCoords;
      updateCoordinates(p.lat, p.lon, p.zoom, false, p.radius);
    } else if (canvas._pendingCoords) {
      const p = canvas._pendingCoords;
      delete canvas._pendingCoords;
      updateCoordinates(p.lat, p.lon, p.zoom, false, p.radius);
    }

    // Map Click Handler (User action = true)
    map.on('click', (e) => {
      updateCoordinates(e.latlng.lat, e.latlng.lng, null, true);
    });

    // Marker Drag Handler (User action = true)
    marker.on('dragend', () => {
      const pos = marker.getLatLng();
      updateCoordinates(pos.lat, pos.lng, null, true);
    });

    // Manual Lat / Lon Input Change Handlers
    if (latInput && lonInput) {
      const onManualInputChange = (e) => {
        if (isInternalUpdating || (e && !e.isTrusted)) return;
        const parsedLat = parseFloat(latInput.value);
        const parsedLon = parseFloat(lonInput.value);
        if (!isNaN(parsedLat) && !isNaN(parsedLon)) {
          updateCoordinates(parsedLat, parsedLon, map.getZoom(), true);
        }
      };
      latInput.addEventListener('change', onManualInputChange);
      lonInput.addEventListener('change', onManualInputChange);
    }

    // Radius Input & City Preset & Dropdown Selector (Auto-Pan & Zoom)
    const citySelectors = parentScope.querySelectorAll('select[name="city_id"], select[name="branch_city_id"], select[name="governorate_id"], [data-city-selector], [data-map-city], [data-gov-selector]');
    citySelectors.forEach((sel) => {
      sel.addEventListener('change', (e) => {
        if (isInternalUpdating) return;
        const selEl = e.target;
        const opt = selEl.selectedOptions && selEl.selectedOptions[0] ? selEl.selectedOptions[0] : null;
        if (!opt) return;

        let cLat = parseFloat(opt.dataset.lat || opt.getAttribute('data-lat'));
        let cLon = parseFloat(opt.dataset.lng || opt.getAttribute('data-lng') || opt.dataset.lon || opt.getAttribute('data-lon'));

        if (isNaN(cLat) || isNaN(cLon)) {
          const val = selEl.value;
          if (val && val.includes(',')) {
            const parts = val.split(',').map((v) => parseFloat(v.trim()));
            cLat = parts[0];
            cLon = parts[1];
          }
        }

        if (!isNaN(cLat) && !isNaN(cLon) && (cLat !== 0 || cLon !== 0)) {
          updateCoordinates(cLat, cLon, 13, false);
        }
      });
    });

    if (radiusInput) {
      const onRadiusChange = () => {
        const rad = parseInt(radiusInput.value, 10);
        if (!isNaN(rad) && rad > 0) {
          if (!circle) {
            const curPos = marker.getLatLng();
            circle = L.circle(curPos, {
              radius: rad,
              color: '#0ea5e9',
              fillColor: '#0ea5e9',
              fillOpacity: 0.18,
              weight: 2,
            }).addTo(map);
            canvas._leaflet_circle = circle;
            container._leaflet_circle = circle;
          } else {
            circle.setRadius(rad);
          }
          map.fitBounds(circle.getBounds(), { padding: [25, 25], maxZoom: 15 });
        }
      };
      radiusInput.addEventListener('input', onRadiusChange);
      radiusInput.addEventListener('change', onRadiusChange);
    }

    // Google Maps link → coordinates. A full link is read here; a short link
    // (maps.app.goo.gl) is followed by the server (/geo/maps-link), which only
    // walks Google's own hosts. The result is applied as a user action, so the
    // city, governorate and address fields fill exactly as a click on the map
    // would fill them.
    if (gmapsInput) {
      let lastResolved = '';
      let resolveTimer = null;
      const applyFromLink = (lat, lon) => {
        container._dawaLocated = true;
        updateCoordinates(lat, lon, 17, true);
        if (!window.dawaInEgypt(lat, lon)) {
          dawaToast('الإحداثيات المستخرجة تقع خارج مصر. تأكد من الرابط قبل الحفظ.', 'warning');
        } else {
          dawaToast('تم تحديد الموقع من رابط خرائط Google وتحديث العنوان والمنطقة.', 'success');
        }
      };
      const onGmapsUrlInput = () => {
        const val = gmapsInput.value.trim();
        if (!val || val === lastResolved) return;
        const local = window.dawaParseMapsCoords(val);
        if (local) {
          applyFromLink(local[0], local[1]);
          lastResolved = gmapsInput.value.trim();
          return;
        }
        if (!/^https:\/\/(maps\.app\.goo\.gl|goo\.gl\/maps|(www\.)?google\.[a-z.]+\/maps|maps\.google\.[a-z.]+)/i.test(val)) return;
        clearTimeout(resolveTimer);
        resolveTimer = setTimeout(async () => {
          gmapsInput.setAttribute('aria-busy', 'true');
          try {
            const res = await fetch('/geo/maps-link?url=' + encodeURIComponent(val), { headers: { Accept: 'application/json' }, credentials: 'same-origin' });
            const data = await res.json().catch(() => ({}));
            if (res.ok && typeof data.lat === 'number' && typeof data.lon === 'number') {
              applyFromLink(data.lat, data.lon);
              lastResolved = gmapsInput.value.trim();
            } else {
              dawaToast(data.error || 'تعذّر استخراج الإحداثيات من هذا الرابط.', 'warning');
            }
          } catch (_) {
            dawaToast('تعذّر الاتصال لقراءة الرابط. تحقق من الإنترنت ثم حاول مجدداً.', 'warning');
          } finally {
            gmapsInput.removeAttribute('aria-busy');
          }
        }, 400);
      };
      gmapsInput.addEventListener('change', onGmapsUrlInput);
      gmapsInput.addEventListener('input', onGmapsUrlInput);
      gmapsInput.addEventListener('paste', () => setTimeout(onGmapsUrlInput, 50));
    }

    // Any deliberate placement counts as "the person chose this location".
    map.on('click', () => { container._dawaLocated = true; container._dawaLocateSession = null; });
    marker.on('dragstart', () => { container._dawaLocated = true; container._dawaLocateSession = null; });
    if (latInput && lonInput) {
      latInput.addEventListener('change', (e) => { if (e.isTrusted) container._dawaLocated = true; });
      lonInput.addEventListener('change', (e) => { if (e.isTrusted) container._dawaLocated = true; });
    }
    container._dawaInitialLatLon = [initialLat, initialLon];

    // Auto Invalidate Size for Modals and Tabs
    const modalParent = container.closest('dialog, .modal, .tab-pane');
    if (modalParent) {
      let isInvalidating = false;
      const resizeObserver = new MutationObserver(() => {
        if (isInvalidating) return;
        const isOpen = modalParent.hasAttribute('open') || modalParent.classList.contains('active') || modalParent.offsetParent !== null;
        if (isOpen) {
          isInvalidating = true;
          requestAnimationFrame(() => {
            if (map) map.invalidateSize();
            isInvalidating = false;
          });
        }
      });
      resizeObserver.observe(modalParent, { attributes: true, attributeFilter: ['style', 'class', 'open'] });
    }

    requestAnimationFrame(() => {
      if (map) map.invalidateSize();
    });
  });
}


if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', () => {
    initMapPickers();
  });
} else {
  initMapPickers();
}

/**
 * Programmatically set the location of a map picker and pan/zoom its Leaflet instance.
 * Used by branch managers, combobox change handlers, and admin city modals.
 */
function dawaSetMapLocation(target, lat, lon, zoom, radius) {
  var el = typeof target === 'string' ? document.querySelector(target) : target;
  if (!el) return;
  var pLat = parseFloat(lat);
  var pLon = parseFloat(lon);
  if (isNaN(pLat) || isNaN(pLon) || (pLat === 0 && pLon === 0)) return;

  var pRad = (typeof radius === 'number' && radius > 0) ? radius : (radius ? parseInt(radius, 10) : null);
  if (isNaN(pRad) || pRad <= 0) pRad = null;
  var z = (typeof zoom === 'number' && zoom > 0) ? zoom : (pRad ? null : 14);

  function doUpdate(container) {
    var canvas = container.querySelector ? container.querySelector('.map-canvas, .map-container, [data-map-canvas], .leaflet-map-canvas') : null;
    var targetMap = (canvas && canvas._leaflet_map) || container._leaflet_map;
    var updateFn = container._updateCoords || (canvas && canvas._updateCoords);

    if (typeof updateFn === 'function') {
      updateFn(pLat, pLon, z, false, pRad);
      if (targetMap) {
        requestAnimationFrame(function() {
          targetMap.invalidateSize();
          var circ = (canvas && canvas._leaflet_circle) || container._leaflet_circle;
          if (pRad && circ) {
            targetMap.fitBounds(circ.getBounds(), { padding: [25, 25], maxZoom: 15 });
          }
        });
      }
      return true;
    }

    if (targetMap) {
      if (z) {
        targetMap.setView([pLat, pLon], z, { animate: false });
      } else {
        targetMap.panTo([pLat, pLon], { animate: false });
      }
      requestAnimationFrame(function() { targetMap.invalidateSize(); });
      return true;
    }
    return false;
  }

  if (!doUpdate(el)) {
    el.dataset.defaultLat = pLat;
    el.dataset.defaultLon = pLon;
    if (pRad) el.dataset.defaultRadius = pRad;
    el._pendingCoords = { lat: pLat, lon: pLon, zoom: z, radius: pRad };
    var innerCanvas = el.querySelector ? el.querySelector('.map-canvas, .map-container, [data-map-canvas], .leaflet-map-canvas') : null;
    if (innerCanvas) {
      innerCanvas._pendingCoords = { lat: pLat, lon: pLon, zoom: z, radius: pRad };
    }
    if (typeof initMapPickers === 'function') {
      initMapPickers();
    }
    setTimeout(function() { doUpdate(el); }, 100);
  }

  // Explicitly synchronize inputs & badge without triggering synthetic change events that mimic manual user actions
  var latInput = el.querySelector('[data-map-lat], [data-map-input="lat"], input[name="latitude"], input[name="branch_lat"], input[name="city_lat"], input[name="gov_lat"]');
  var lonInput = el.querySelector('[data-map-lon], [data-map-input="lon"], input[name="longitude"], input[name="branch_lon"], input[name="city_lon"], input[name="gov_lon"]');
  var radiusInput = el.querySelector('[data-map-radius], [data-map-input="radius"], input[name="radius"], input[name="coverage_radius_meters"], input[name="gov_coverage_radius_meters"]');

  if (!latInput || !lonInput || !radiusInput) {
    var parentScope = el.closest ? (el.closest('form') || el.closest('.modal-card') || el.closest('.glass-panel') || el.closest('.card')) : null;
    if (parentScope) {
      if (!latInput) latInput = parentScope.querySelector('[data-map-input="lat"], input[name="city_lat"], input[name="gov_lat"]');
      if (!lonInput) lonInput = parentScope.querySelector('[data-map-input="lon"], input[name="city_lon"], input[name="gov_lon"]');
      if (!radiusInput) radiusInput = parentScope.querySelector('[data-map-radius], [data-map-input="radius"], input[name="radius"], input[name="coverage_radius_meters"], input[name="gov_coverage_radius_meters"]');
    }
  }

  if (latInput && parseFloat(latInput.value) !== pLat) {
    latInput.value = pLat.toFixed(6);
    latInput.dispatchEvent(new Event('input', { bubbles: true }));
  }
  if (lonInput && parseFloat(lonInput.value) !== pLon) {
    lonInput.value = pLon.toFixed(6);
    lonInput.dispatchEvent(new Event('input', { bubbles: true }));
  }
  if (pRad && radiusInput && parseInt(radiusInput.value, 10) !== pRad) {
    radiusInput.value = pRad;
    radiusInput.dispatchEvent(new Event('input', { bubbles: true }));
  }
  var badge = el.querySelector('[data-map-badge], [data-map-coords-badge]');
  if (badge) badge.textContent = pLat.toFixed(4) + ', ' + pLon.toFixed(4);
  var gmapsInput = el.querySelector('[data-map-google-url], [data-map-input="google_url"], input[name="google_maps_url"], input[name="branch_google_maps_url"]');
  if (gmapsInput) gmapsInput.value = 'https://www.google.com/maps?q=' + pLat + ',' + pLon;

  window.dispatchEvent(new CustomEvent('dawa-coords-change', {
    detail: {
      lat: pLat,
      lon: pLon,
      radius: pRad,
      targetId: el.id || '',
      container: el,
      userAction: false
    }
  }));
}
window.dawaSetMapLocation = dawaSetMapLocation;
window.setMapPickerLocation = dawaSetMapLocation;

/* --------------------------------------------------------------------------
   "موقعي الحالي" — one delegated handler for the eight buttons that ask for it.

   The markup is duplicated across map_picker.templ, admin_cities.templ (four
   of them), customer_branches.templ, customer_branch_form.templ,
   vendor_branches.templ, vendor_branch_form.templ and
   vendor_offer_locations.templ. The behaviour never was: there is one
   implementation, and it used to be bound per map at initialisation. Three
   things followed, and all three read to a user as "the button does nothing":

     - A button rendered after initMapPickers ran — inside a modal, an Alpine
       template, an htmx swap — never got a listener at all.
     - A page with several pickers resolved the button through a document-wide
       fallback, so the first button could drive the wrong map.
     - The failure messages did not distinguish "your browser will not do this
       over plain HTTP" from "you denied permission" from "the fix timed out",
       and the label was overwritten with a hard-coded string that then replaced
       whatever that particular button said.

   Delegation fixes the first two: the listener is on the document, so it does
   not care when the button appeared.
   -------------------------------------------------------------------------- */
(function () {
  'use strict';

  var LOCATE_SELECTOR = '[data-map-locate], [data-locate-me-btn], .btn-locate';

  // How long to keep listening for a better fix, and what counts as good.
  // A phone's GPS settles to 5–30 m within seconds. A desktop has no GPS: the
  // browser answers from Wi-Fi (50–500 m) or, with no Wi-Fi scan, from the
  // internet provider's IP address — which in Egypt routinely names a city in
  // another governorate. That is how a pharmacy in Sohag was saved in Cairo:
  // the old code took the first, coarse answer (even a cached one) and said
  // "located" without saying how rough it was.
  var WATCH_MS = 15000;
  var GOOD_M = 100;       // stop listening early
  var USABLE_M = 1500;    // apply, but ask the person to check the pin
  var REJECT_M = 5000;    // IP-level: do not move the pin at all

  function setBusy(btn, busy) {
    if (busy) {
      if (!btn._originalLabel) {
        btn._originalLabel = Array.prototype.map.call(btn.childNodes, function (n) { return n.cloneNode(true); });
      }
      btn.disabled = true;
      btn.setAttribute('aria-busy', 'true');
      btn.textContent = 'جارٍ التحديد بدقة…';
      return;
    }
    btn.disabled = false;
    btn.removeAttribute('aria-busy');
    if (btn._originalLabel) {
      btn.replaceChildren.apply(btn, btn._originalLabel.map(function (n) { return n.cloneNode(true); }));
    }
  }

  function formatAccuracy(m) {
    return m >= 1000 ? (m / 1000).toFixed(1) + ' كم' : Math.round(m) + ' متر';
  }

  function applyPosition(btn, lat, lon) {
    var container = btn.closest('[data-map-picker]');
    var setCoords = container && container._updateCoords;
    if (typeof setCoords === 'function') {
      container._dawaLocated = true;
      setCoords(lat, lon, 17, true);
      return;
    }
    // No map beside this button: fill the form's coordinate inputs.
    var scope = btn.closest('form') || document;
    var latInput = scope.querySelector('[data-map-input="lat"], input[name="latitude"]');
    var lonInput = scope.querySelector('[data-map-input="lon"], input[name="longitude"]');
    if (latInput) { latInput.value = lat.toFixed(8); latInput.dispatchEvent(new Event('input', { bubbles: true })); }
    if (lonInput) { lonInput.value = lon.toFixed(8); lonInput.dispatchEvent(new Event('input', { bubbles: true })); }
    if (typeof window.syncCityDropdownsWithCoordinates === 'function') {
      window.syncCityDropdownsWithCoordinates(lat, lon);
    }
    if (typeof window.fetchDetailedAddressFromCoords === 'function') {
      window.fetchDetailedAddressFromCoords(lat, lon, btn);
    }
  }

  function describeError(err) {
    if (!err) return 'تعذّر تحديد موقعك. حرّك المؤشر على الخريطة أو الصق رابط خرائط Google.';
    switch (err.code) {
      case 1:
        return 'تم رفض إذن الوصول للموقع. فعّل إذن الموقع من إعدادات المتصفح، أو حرّك المؤشر على الخريطة، أو الصق رابط خرائط Google.';
      case 2:
        return 'خدمة تحديد الموقع غير متاحة على هذا الجهاز. حرّك المؤشر على الخريطة أو الصق رابط خرائط Google.';
      case 3:
        return 'لم يصل موقع دقيق في الوقت المحدد. حرّك المؤشر على الخريطة أو الصق رابط خرائط Google.';
      default:
        return 'تعذّر تحديد موقعك. حرّك المؤشر على الخريطة أو الصق رابط خرائط Google.';
    }
  }

  /* One session per click: watchPosition with high accuracy and no cache,
   * keeping the most accurate reading. A reading is applied only when it is
   * better than the one already shown, and only while the person has not
   * placed the pin themselves since clicking. */
  function locate(btn) {
    if (!window.isSecureContext) {
      dawaToast('تحديد الموقع يتطلب اتصالاً آمناً (HTTPS). افتح الموقع عبر رابط آمن ثم حاول مجدداً.', 'warning');
      return;
    }
    if (!navigator.geolocation) {
      dawaToast('متصفحك لا يدعم خاصية تحديد الموقع. حرّك المؤشر على الخريطة أو الصق رابط خرائط Google.', 'warning');
      return;
    }

    var container = btn.closest('[data-map-picker]');
    var session = {};
    if (container) container._dawaLocateSession = session;
    var best = null;
    var applied = null;
    var watchId = null;
    var done = false;

    setBusy(btn, true);

    function stillMine() {
      return !container || container._dawaLocateSession === session;
    }

    function finish(err) {
      if (done) return;
      done = true;
      if (watchId !== null) navigator.geolocation.clearWatch(watchId);
      clearTimeout(timer);
      setBusy(btn, false);
      if (!stillMine()) return; // the person placed the pin meanwhile
      if (container) container._dawaLocateSession = null;

      if (!best) {
        dawaToast(describeError(err), 'warning');
        return;
      }
      var acc = best.coords.accuracy;
      if (acc > REJECT_M) {
        dawaToast('الموقع الذي أعطاه المتصفح تقريبي جداً (دقة نحو ' + formatAccuracy(acc) + ') لأن هذا الجهاز لا يحتوي على GPS، فلم نعتمده. حرّك المؤشر على الخريطة إلى مكانك، أو الصق رابط موقعك من خرائط Google، أو استخدم الهاتف.', 'warning');
        return;
      }
      if (acc > USABLE_M) {
        dawaToast('تم تحديد موقع تقريبي (دقة نحو ' + formatAccuracy(acc) + '). تأكد من مكان المؤشر واسحبه إلى الموقع الصحيح قبل الحفظ.', 'warning');
        return;
      }
      dawaToast('تم تحديد موقعك (دقة نحو ' + formatAccuracy(acc) + ') وتحديث العنوان والمنطقة. راجع مكان المؤشر قبل الحفظ.', 'success');
    }

    function onReading(pos) {
      if (done || !stillMine()) return;
      var acc = pos.coords.accuracy || Infinity;
      if (best && acc >= best.coords.accuracy) return;
      best = pos;
      if (acc <= REJECT_M && (!applied || acc < applied)) {
        applied = acc;
        applyPosition(btn, pos.coords.latitude, pos.coords.longitude);
        if (container) container._dawaLocateSession = session; // applyPosition is ours, not the person's
      }
      if (acc <= GOOD_M) finish();
    }

    var timer = setTimeout(function () { finish(); }, WATCH_MS);
    watchId = navigator.geolocation.watchPosition(
      onReading,
      function (err) {
        console.warn('geolocation:', err && err.message);
        // Permission refused ends the session; a timeout or a transient
        // failure lets the watch continue until WATCH_MS.
        if (err && err.code === 1) finish(err);
        else if (!best && err && err.code === 2) finish(err);
      },
      { enableHighAccuracy: true, timeout: WATCH_MS, maximumAge: 0 }
    );
  }

  document.addEventListener('click', function (e) {
    var btn = e.target && e.target.closest ? e.target.closest(LOCATE_SELECTOR) : null;
    if (!btn || btn.disabled) return;
    e.preventDefault();
    locate(btn);
  });

  /* A branch saved with the picker's untouched default (central Cairo) is the
   * other way a branch ends up in the wrong governorate: nobody moved the pin.
   * Saving asks once; a second press saves anyway (the default may be right). */
  document.addEventListener('submit', function (e) {
    var form = e.target;
    if (!form || form.tagName !== 'FORM') return;
    var picker = form.querySelector('[data-map-picker][data-require-location]');
    if (!picker || picker._dawaLocated || form.dataset.locationConfirmed === 'true') return;
    var latEl = form.querySelector('[data-map-lat], [data-map-input="lat"]');
    var lonEl = form.querySelector('[data-map-lon], [data-map-input="lon"]');
    var lat = latEl ? parseFloat(latEl.value) : NaN;
    var lon = lonEl ? parseFloat(lonEl.value) : NaN;
    var isDefault = Math.abs(lat - 30.0444) < 1e-4 && Math.abs(lon - 31.2357) < 1e-4;
    if (!isDefault) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    form.dataset.locationConfirmed = 'true';
    delete form.dataset.submitting;
    var submitBtn = form.querySelector('button[type="submit"], input[type="submit"]');
    if (submitBtn) setTimeout(function () { submitBtn.classList.remove('is-busy'); }, 40);
    dawaToast('لم يتم تحديد موقع الفرع بعد، والمؤشر على وسط القاهرة. اضغط «موقعي الحالي» أو حرّك المؤشر أو الصق رابط خرائط Google، أو اضغط حفظ مرة أخرى إذا كان الموقع صحيحاً.', 'warning');
    picker.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }, true);
})();

// Global helper to search coordinate fallbacks by Egyptian city or governorate name
// dawaPreviewRadius(input, previewId, pickerId): live radius label and circle
// while an admin types a coverage radius (data-on-input on the city and
// governorate forms).
window.dawaPreviewRadius = function (input, previewId, pickerId) {
  var val = parseInt(input.value, 10);
  var prev = document.getElementById(previewId);
  if (prev && !isNaN(val)) {
    prev.textContent = val >= 1000 ? (val / 1000).toFixed(1) + ' كم' : val + ' متر';
  }
  var picker = document.getElementById(pickerId);
  if (picker && picker._leaflet_circle && !isNaN(val) && val > 0) {
    picker._leaflet_circle.setRadius(val);
    if (picker._leaflet_map) {
      picker._leaflet_map.fitBounds(picker._leaflet_circle.getBounds(), { padding: [25, 25], maxZoom: 15 });
    }
  }
};

window.findCityCoordsByName = function(name) {
  if (!name) return null;
  const clean = String(name).trim().toLowerCase()
    .replace(/[أإآٱ]/g, 'ا')
    .replace(/ى/g, 'ي')
    .replace(/ة/g, 'ه');
  for (const c of (window.DAWA_EGYPT_CITY_COORDS || [])) {
    const cName = c.name.toLowerCase()
      .replace(/[أإآٱ]/g, 'ا')
      .replace(/ى/g, 'ي')
      .replace(/ة/g, 'ه');
    if (cName === clean || clean.includes(cName) || cName.includes(clean)) {
      return [c.lat, c.lon];
    }
  }
  return null;
};

