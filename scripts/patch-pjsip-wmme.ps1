# Pinned PJSIP 2.17 extension: retain the full Unicode MMDevice name alongside
# its legacy fixed-size name, and expose it using PJSIP's own global-id lookup.
# Every replacement is exact and unique: a new upstream version must be reviewed.
[CmdletBinding()]
param([Parameter(Mandatory = $true)][string]$SourceRoot)

$ErrorActionPreference = 'Stop'
$sourceEncoding = [System.Text.Encoding]::GetEncoding(28591)

function Replace-Once([string]$Text, [string]$Before, [string]$After) {
    # Literal here-strings follow the script checkout's line endings.
    $Before = $Before.Replace("`r`n", "`n")
    $After = $After.Replace("`r`n", "`n")
    $count = ([regex]::Matches($Text, [regex]::Escape($Before))).Count
    if ($count -ne 1) { throw "PJSIP WMME patch: expected one occurrence, found $count`: $Before" }
    return $Text.Replace($Before, $After)
}

$wmmePath = Join-Path $SourceRoot 'pjmedia\src\pjmedia-audiodev\wmme_dev.c'
$wmme = [System.IO.File]::ReadAllText($wmmePath, $sourceEncoding).Replace("`r`n", "`n")
$wmme = Replace-Once $wmme '    const wchar_t               *endpointId;' @'
    const wchar_t               *endpointId;
    /* DringgPhone: pool-owned, valid until this factory is refreshed/destroyed. */
    const char                  *full_name_utf8;
'@

$factoryMarker = @'
/*
 * Init WMME audio driver.
 */
'@
$wmme = Replace-Once $wmme $factoryMarker @'
/* DringgPhone: caller resolves the global id with lookup_dev(), not WinMM order. */
PJ_DEF(const char*) dringg_pjmedia_wmme_full_name(pjmedia_aud_dev_factory *f,
                                                unsigned index)
{
    struct wmme_factory *wf;
    if (!f || f->op != &factory_op)
        return NULL;
    wf = (struct wmme_factory*)f;
    if (index >= wf->dev_count)
        return NULL;
    return wf->dev_info[index].full_name_utf8;
}

/*
 * Init WMME audio driver.
 */
'@

$namesMarker = @'
static void get_dev_names(pjmedia_aud_dev_factory *f)
{
    struct wmme_factory *wf = (struct wmme_factory*)f;
'@
$wmme = Replace-Once $wmme $namesMarker @'
/* DringgPhone: do not send the full name through CP_ACP or a fixed buffer. */
static void dringg_cache_wmme_name(struct wmme_factory *wf,
                                   struct wmme_dev_info *dev,
                                   const wchar_t *name)
{
    int size;
    char *utf8;
    if (!name || !name[0])
        return;
    size = WideCharToMultiByte(CP_UTF8, 0, name, -1, NULL, 0, NULL, NULL);
    if (size <= 1)
        return;
    utf8 = (char*)pj_pool_alloc(wf->pool, (pj_size_t)size);
    if (WideCharToMultiByte(CP_UTF8, 0, name, -1, utf8, size, NULL, NULL) == size)
        dev->full_name_utf8 = utf8;
}

static void get_dev_names(pjmedia_aud_dev_factory *f)
{
    struct wmme_factory *wf = (struct wmme_factory*)f;
'@

$valueMarker = @'
        hr = IPropertyStore_GetValue(pProps, &PKEY_Device_FriendlyName,
                                     &varName);
        if (FAILED(hr))
            goto cleanup;
'@
$wmme = Replace-Once $wmme $valueMarker @'
        hr = IPropertyStore_GetValue(pProps, &PKEY_Device_FriendlyName,
                                     &varName);
        if (FAILED(hr) || varName.vt != VT_LPWSTR || !varName.pwszVal)
            goto cleanup;
'@

$conversionMarker = '                pj_unicode_to_ansi(varName.pwszVal, '
$wmme = Replace-Once $wmme $conversionMarker @'
                dringg_cache_wmme_name(wf, &wf->dev_info[i], varName.pwszVal);
                pj_unicode_to_ansi(varName.pwszVal,
'@

# Clear the PROPVARIANT on every path, including a property-store failure.
$cleanupMarker = @'
        PropVariantClear(&varName);

    cleanup:
'@
$wmme = Replace-Once $wmme $cleanupMarker @'
    cleanup:
        PropVariantClear(&varName);
'@

$audioPath = Join-Path $SourceRoot 'pjmedia\src\pjmedia\audiodev.c'
$audio = [System.IO.File]::ReadAllText($audioPath, $sourceEncoding).Replace("`r`n", "`n")
$infoMarker = '/* API: Get device information. */'
$audio = Replace-Once $audio $infoMarker @'
#if PJMEDIA_AUDIO_DEV_HAS_WMME
/* DringgPhone's Windows build only. The borrowed string is copied by the core
 * on its engine thread before a subsequent device refresh can release it. */
PJ_DECL(const char*) dringg_pjmedia_wmme_full_name(pjmedia_aud_dev_factory *f,
                                                 unsigned index);
PJ_DEF(const char*) dringg_pjmedia_aud_full_name(pjmedia_aud_dev_index id)
{
    pjmedia_aud_dev_factory *f;
    unsigned index;
    if (!aud_subsys.pf || id < 0 || (unsigned)id >= aud_subsys.dev_cnt ||
        lookup_dev(id, &f, &index) != PJ_SUCCESS)
        return NULL;
    return dringg_pjmedia_wmme_full_name(f, index);
}
#endif

/* API: Get device information. */
'@

# Write only after all pinned-source checks pass.
[System.IO.File]::WriteAllText($wmmePath, $wmme, $sourceEncoding)
[System.IO.File]::WriteAllText($audioPath, $audio, $sourceEncoding)
