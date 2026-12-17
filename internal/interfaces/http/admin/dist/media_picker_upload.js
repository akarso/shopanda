// media_picker_upload.js — "Upload new" in the media picker dialog (PR-1974).
// The picker calls bind with the admin upload function; the uploaded file
// comes back through onUploaded so the picker can select it. File types
// match the Media screen; the server checks the file as it does there.
(function (root) {
    "use strict";

    var ACCEPT = "image/*,.ico,image/x-icon,.svg,image/svg+xml";

    function controlsHTML() {
        return '<div class="media-picker-upload">' +
            '<label>Upload new <input type="file" id="media-picker-upload-input" accept="' + ACCEPT + '"></label>' +
            '<progress id="media-picker-upload-progress" value="0" max="100" hidden></progress>' +
            '</div>';
    }

    // assetFromUploadBody returns the created asset from the upload answer,
    // or null when it has no id.
    function assetFromUploadBody(body) {
        var data = body && body.data;
        var asset = data && (data.asset || data);
        if (!asset || !asset.id) {
            return null;
        }
        return asset;
    }

    // bind uploads the file chosen in input. deps: upload(file, onProgress)
    // → Promise of the answer body, normalize(assets) → assets,
    // onUploaded(asset), showMessage(text, isError), errorMessage(err,
    // fallback). The change handler returns its promise (tests wait on it).
    function bind(input, progress, deps) {
        function done() {
            input.disabled = false;
            input.value = "";
            progress.hidden = true;
            progress.value = 0;
        }
        input.addEventListener("change", function () {
            var file = input.files && input.files[0];
            if (!file) {
                return Promise.resolve();
            }
            input.disabled = true;
            progress.hidden = false;
            progress.value = 0;
            deps.showMessage("", false);
            return deps.upload(file, function (percent) {
                progress.value = percent;
            }).then(function (body) {
                done();
                var asset = assetFromUploadBody(body);
                if (!asset) {
                    deps.showMessage("Upload finished, but the answer has no file id. Find the file in the list.", true);
                    return;
                }
                deps.onUploaded(deps.normalize([asset])[0]);
            }, function (err) {
                done();
                deps.showMessage(deps.errorMessage(err, "Upload failed."), true);
            });
        });
    }

    var api = { controlsHTML: controlsHTML, assetFromUploadBody: assetFromUploadBody, bind: bind };
    if (typeof module !== "undefined" && module.exports) {
        module.exports = api;
    }
    root.ShopandaMediaPickerUpload = api;
})(typeof window !== "undefined" ? window : globalThis);
