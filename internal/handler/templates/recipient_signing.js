(() => {
  "use strict";

  const token = window.location.hash.slice(1);
  const message = document.getElementById("message");
  const phoneStep = document.getElementById("phoneStep");
  const otpStep = document.getElementById("otpStep");
  const profileStep = document.getElementById("profileStep");
  const phoneInput = document.getElementById("phone");
  const profileSelect = document.getElementById("profile");
  const fullNameInput = document.getElementById("fullName");
  const roleTitleInput = document.getElementById("roleTitle");
  const workplaceSelect = document.getElementById("workplace");
  const consentCheckbox = document.getElementById("consent");
  let context;
  let otpVerified = false;

  function showMessage(text, isError = false) {
    message.textContent = text;
    message.classList.toggle("error", isError);
  }

  async function api(path, body) {
    const response = await fetch(`/api/public/recipient-signing/${path}`, {
      method: "POST",
      cache: "no-store",
      credentials: "omit",
      headers: {
        "Content-Type": "application/json",
        "X-Recipient-Token": token
      },
      body: JSON.stringify(body || {})
    });
    const result = await response.json().catch(() => ({}));
    if (!response.ok || result.success !== true) {
      throw new Error(result.message || "Permintaan belum dapat diproses.");
    }
    return result;
  }

  function setBusy(button, busy, text) {
    button.disabled = busy;
    if (busy) {
      button.dataset.label = button.textContent;
      button.textContent = text;
    } else if (button.dataset.label) {
      button.textContent = button.dataset.label;
      delete button.dataset.label;
    }
  }

  function selectedProfile() {
    return profileSelect.value === "__new__"
      ? null
      : (profileSelect.options[profileSelect.selectedIndex]?.dataset || null);
  }

  function renderProfiles(profiles) {
    profileSelect.replaceChildren();
    const newOption = document.createElement("option");
    newOption.value = "__new__";
    newOption.textContent = profiles.length ? "Gunakan profil baru" : "Daftarkan penerima baru";
    profileSelect.append(newOption);
    for (const profile of profiles) {
      const option = document.createElement("option");
      option.value = profile.id;
      option.textContent = profile.full_name;
      option.dataset.fullName = profile.full_name;
      option.dataset.roleTitle = profile.role_title || "";
      profileSelect.append(option);
    }
    profileSelect.dispatchEvent(new Event("change"));
  }

  profileSelect.addEventListener("change", () => {
    const selected = selectedProfile();
    fullNameInput.value = selected?.fullName || "";
    roleTitleInput.value = selected?.roleTitle || "";
    fullNameInput.readOnly = Boolean(selected);
  });

  document.getElementById("sendOtp").addEventListener("click", async (event) => {
    const button = event.currentTarget;
    setBusy(button, true, "Mengirim kode...");
    try {
      const result = await api("otp", { phone: phoneInput.value });
      otpStep.hidden = false;
      showMessage(result.message);
    } catch (error) {
      showMessage(error.message, true);
    } finally {
      setBusy(button, false);
    }
  });

  document.getElementById("verifyOtp").addEventListener("click", async (event) => {
    const button = event.currentTarget;
    setBusy(button, true, "Memverifikasi...");
    try {
      await api("verify", {
        phone: phoneInput.value,
        code: document.getElementById("otp").value
      });
      otpVerified = true;
      await loadProfiles();
      profileStep.hidden = false;
      showMessage("Nomor telepon berhasil diverifikasi. Periksa dan lengkapi data penerima.");
    } catch (error) {
      showMessage(error.message, true);
    } finally {
      setBusy(button, false);
    }
  });

  document.getElementById("confirm").addEventListener("click", async (event) => {
    const button = event.currentTarget;
    setBusy(button, true, "Mencatat penerimaan...");
    try {
      const selected = selectedProfile();
      await api("confirm", {
        phone: phoneInput.value,
        recipient_id: profileSelect.value === "__new__" ? "" : profileSelect.value,
        full_name: fullNameInput.value,
        role_title: roleTitleInput.value,
        workplace_type: workplaceSelect.options[workplaceSelect.selectedIndex].dataset.type,
        workplace_id: workplaceSelect.value,
        consent_accepted: consentCheckbox.checked
      });
      phoneStep.hidden = true;
      otpStep.hidden = true;
      profileStep.hidden = true;
      showMessage(`Penerimaan berhasil dicatat atas nama ${selected?.fullName || fullNameInput.value.trim()}.`);
      window.history.replaceState(null, "", window.location.pathname);
    } catch (error) {
      showMessage(error.message, true);
    } finally {
      setBusy(button, false);
    }
  });

  async function loadProfiles() {
    const workplace = workplaceSelect.options[workplaceSelect.selectedIndex];
    if (!workplace) {
      throw new Error("Tempat kerja tujuan belum tersedia.");
    }
    const result = await api("profiles", {
      phone: phoneInput.value,
      workplace_type: workplace.dataset.type,
      workplace_id: workplace.value
    });
    renderProfiles(result.profiles || []);
  }

  workplaceSelect.addEventListener("change", async () => {
    if (!otpVerified) return;
    try {
      await loadProfiles();
    } catch (error) {
      showMessage(error.message, true);
    }
  });

  async function initialize() {
    if (!token) {
      showMessage("Tautan tanda tangan tidak memuat token yang valid. Buka kembali tautan dari pengirim.", true);
      return;
    }
    try {
      context = await api("context");
      const docInfo = context.document || {};
      const summary = docInfo.doc_number
        ? `${docInfo.doc_number} (${docInfo.doc_type})`
        : (docInfo.doc_type || "Dokumen transaksi");
      documentInfo.hidden = false;
      document.getElementById("documentSummary").textContent = summary;
      document.getElementById("targetSummary").textContent =
        `Tujuan penerimaan: ${context.target.label}`;
      document.getElementById("consentText").textContent = context.consent_text;
      workplaceSelect.replaceChildren();
      for (const workplace of context.workplaces || []) {
        const option = document.createElement("option");
        option.value = workplace.id;
        option.textContent = workplace.label;
        option.dataset.type = workplace.type;
        workplaceSelect.append(option);
      }
      phoneStep.hidden = false;
      showMessage("Periksa tujuan transaksi sebelum melanjutkan.");
    } catch (error) {
      showMessage(error.message, true);
    }
  }

  const documentInfo = document.getElementById("documentInfo");
  initialize();
})();
