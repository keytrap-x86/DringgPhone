use dringg_app_core::{
    domain::Uuid,
    platform::{SecretStore, SecretStoreError},
};

pub struct NativeSecrets {
    pub service: String,
}
impl NativeSecrets {
    fn entry(&self, id: Uuid) -> Result<keyring::Entry, keyring::Error> {
        keyring::Entry::new(&self.service, &id.to_string())
    }
    fn error(op: &str, _: keyring::Error) -> SecretStoreError {
        // Do not propagate arbitrary OS error text through the credential boundary.
        SecretStoreError {
            operation: op.into(),
            status: None,
            message: "Native credential store access failed".into(),
        }
    }
}
impl SecretStore for NativeSecrets {
    fn password(&self, id: Uuid) -> Result<Option<String>, SecretStoreError> {
        match self.entry(id).and_then(|e| e.get_password()) {
            Ok(p) => Ok(Some(p)),
            Err(keyring::Error::NoEntry) => Ok(None),
            Err(e) => Err(Self::error("read", e)),
        }
    }
    fn set_password(&self, password: &str, id: Uuid) -> Result<(), SecretStoreError> {
        self.entry(id)
            .and_then(|e| e.set_password(password))
            .map_err(|e| Self::error("write", e))
    }
    fn delete_password(&self, id: Uuid) -> Result<(), SecretStoreError> {
        match self.entry(id).and_then(|e| e.delete_credential()) {
            Ok(()) | Err(keyring::Error::NoEntry) => Ok(()),
            Err(e) => Err(Self::error("delete", e)),
        }
    }
}

/// Owned and used only by the serial worker; no Objective-C object crosses threads.
pub struct Ringtone {
    #[cfg(target_os = "macos")]
    sound: Option<objc2::rc::Retained<objc2_app_kit::NSSound>>,
    #[cfg(not(target_os = "macos"))]
    player: Box<dyn dringg_app_platform::ringtone::RingtonePlayer>,
    ringing: bool,
}
impl Ringtone {
    pub fn new() -> Self {
        Self {
            #[cfg(target_os = "macos")]
            sound: None,
            #[cfg(not(target_os = "macos"))]
            player: dringg_app_platform::ringtone::system_ringtone(),
            ringing: false,
        }
    }
    pub fn update(&mut self, wanted: bool) {
        if self.ringing == wanted {
            return;
        }
        self.ringing = wanted;
        #[cfg(target_os = "macos")]
        {
            use objc2::AnyThread;
            use objc2_app_kit::NSSound;
            use objc2_foundation::{NSData, NSString};
            if wanted && self.sound.is_none() {
                let data =
                    NSData::with_bytes(include_bytes!("../../../../assets/audio/ringtone.wav"));
                // SAFETY: NSSound init receives live NSData and this worker exclusively owns the returned object.
                self.sound = NSSound::initWithData(NSSound::alloc(), &data);
                if let Some(sound) = &self.sound {
                    sound.setLoops(true);
                    sound.setName(Some(&NSString::from_str("Dringg ringtone")));
                }
            }
            if let Some(sound) = &self.sound {
                if wanted {
                    sound.setCurrentTime(0.0);
                    sound.play();
                } else {
                    sound.stop();
                }
            }
        }
        #[cfg(not(target_os = "macos"))]
        if wanted {
            if let Err(e) = self.player.start() {
                eprintln!("Ringtone: {e}");
            }
        } else {
            self.player.stop();
        }
    }
}
impl Drop for Ringtone {
    fn drop(&mut self) {
        self.update(false);
    }
}

/// Permission is requested by native AVFoundation before the first call/answer, never by WebRTC.
pub fn prepare_microphone() -> Result<(), String> {
    #[cfg(target_os = "macos")]
    {
        use objc2_av_foundation::{AVAuthorizationStatus, AVCaptureDevice, AVMediaTypeAudio};
        // SAFETY: AVMediaTypeAudio is Apple's static audio media constant; callback owns its sender.
        unsafe {
            let Some(audio) = AVMediaTypeAudio else {
                return Err("Microphone permission API unavailable".into());
            };
            if AVCaptureDevice::authorizationStatusForMediaType(audio)
                != AVAuthorizationStatus::NotDetermined
            {
                return Ok(());
            }
            let (tx, rx) = std::sync::mpsc::sync_channel(1);
            let callback = block2::RcBlock::new(move |_: objc2::runtime::Bool| {
                let _ = tx.send(());
            });
            AVCaptureDevice::requestAccessForMediaType_completionHandler(audio, &callback);
            // Permission callbacks run on Apple's dispatch queue; only this worker waits.
            rx.recv_timeout(std::time::Duration::from_secs(25)).map_err(|_| "Microphone permission request timed out; retry after answering the system prompt".to_string())?;
        }
    }
    Ok(())
}
pub fn microphone_notice() -> Option<String> {
    #[cfg(target_os = "macos")]
    {
        use objc2_av_foundation::{AVAuthorizationStatus, AVCaptureDevice, AVMediaTypeAudio};
        // SAFETY: querying the process's audio authorization uses Apple's documented media constant.
        unsafe {
            if AVMediaTypeAudio.is_some_and(|audio| {
                matches!(
                    AVCaptureDevice::authorizationStatusForMediaType(audio),
                    AVAuthorizationStatus::Denied | AVAuthorizationStatus::Restricted
                )
            }) {
                return Some("Microphone access is off. Enable Dringg Phone in System Settings → Privacy & Security → Microphone.".into());
            }
        }
    }
    None
}
