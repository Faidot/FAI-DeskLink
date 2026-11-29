// FAI DeskLink Camera: a free Windows 11 virtual camera.
//
// How it works (in simple words)
//   1. This DLL is a Media Foundation "media source" (a COM object). Windows 11's camera service,
//      Frame Server, loads it when an app (Meet, Zoom, Teams, the Camera app, OBS...) opens the
//      camera called "FAI DeskLink Camera". No kernel driver, so no paid driver certificate.
//   2. FAI DeskLink itself calls FaiVcamStart(), which uses MFCreateVirtualCamera (Windows 11,
//      build 22000+) to add the camera for this user while the app runs.
//   3. While an app streams from the camera, this DLL connects to FAI DeskLink on
//      127.0.0.1:24803 and receives ready-made NV12 pictures (the other computer's camera).
//      That connection is how FAI DeskLink knows "an app is using the camera now" and asks the
//      other computer to switch its camera on. When the app stops, the connection closes and the
//      other computer's camera switches off a few seconds later.
//
// Registration (HKLM, needs administrator once): regsvr32 FAI-DeskLink-Camera.dll. The DLL must
// sit in a folder the Frame Server services (Local Service / Local System) can read, such as
// C:\Program Files\FAI DeskLink.
//
// Structure follows Simon Mourier's MIT-licensed VCamSample (github.com/smourier/VCamSample),
// rewritten without WIL/C++/WinRT so it builds with MinGW as well as MSVC.

#define WIN32_LEAN_AND_MEAN
#define NOMINMAX
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mferror.h>
#include <propvarutil.h>
#include <string.h>
#include <stdint.h>
#include <new>

// ------------------------------------------------------------------------------------------------
// Definitions the MinGW headers do not have (values from the Windows SDK, via microsoft/windows-rs)

static const GUID CLSID_FaiCamera = {0x6f3a1c52, 0x8d2e, 0x4b7a, {0x9c, 0x41, 0x2e, 0x5b, 0x7d, 0x90, 0xa1, 0xc3}};
#define FAI_CLSID_STR L"{6F3A1C52-8D2E-4B7A-9C41-2E5B7D90A1C3}"

static const GUID kMF_DEVICESTREAM_STREAM_CATEGORY = {0x2939e7b8, 0xa62e, 0x4579, {0xb6, 0x74, 0xd4, 0x07, 0x3d, 0xfa, 0xbb, 0xba}};
static const GUID kMF_DEVICESTREAM_STREAM_ID = {0x11bd5120, 0xd124, 0x446b, {0x88, 0xe6, 0x17, 0x06, 0x02, 0x57, 0xff, 0xf9}};
static const GUID kMF_DEVICESTREAM_FRAMESERVER_SHARED = {0x1cb378e9, 0xb279, 0x41d4, {0xaf, 0x97, 0x34, 0xa2, 0x43, 0xe6, 0x83, 0x20}};
static const GUID kMF_DEVICESTREAM_ATTRIBUTE_FRAMESOURCE_TYPES = {0x17145fd1, 0x1b2b, 0x423c, {0x80, 0x01, 0x2b, 0x68, 0x33, 0xed, 0x35, 0x88}};
static const GUID kMF_VIRTUALCAMERA_PROVIDE_ASSOCIATED_CAMERA_SOURCES = {0xf0273718, 0x4a4d, 0x4ac5, {0xa1, 0x5d, 0x30, 0x5e, 0xb5, 0xe9, 0x06, 0x67}};
static const GUID kMF_DEVICEMFT_SENSORPROFILE_COLLECTION = {0x36ebdc44, 0xb12c, 0x441b, {0x89, 0xf4, 0x08, 0xb2, 0xf4, 0x1a, 0x9c, 0xfc}};
static const GUID kMFT_TRANSFORM_CLSID_Attribute = {0x6821c42b, 0x65a4, 0x4e82, {0x99, 0xbc, 0x9a, 0x88, 0x20, 0x5e, 0xcd, 0x0c}};
static const GUID kKSCAMERAPROFILE_Legacy = {0xb4894d81, 0x62b7, 0x4eec, {0x87, 0x40, 0x80, 0x65, 0x8c, 0x4a, 0x9d, 0x3e}};
static const GUID kPINNAME_VIDEO_CAPTURE = {0xfb6c4281, 0x0353, 0x11d1, {0x90, 0x5f, 0x00, 0x00, 0xc0, 0xcc, 0x16, 0xba}};
static const GUID kMFSampleExtension_Token = {0x8294da66, 0xf328, 0x4805, {0xb5, 0x51, 0x00, 0xde, 0xb4, 0xc5, 0x7a, 0x61}};
static const GUID kMF_MT_MAJOR_TYPE = {0x48eba18e, 0xf8c9, 0x4687, {0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}};
static const GUID kMF_MT_SUBTYPE = {0xf7e34c9a, 0x42e8, 0x4714, {0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}};
static const GUID kMF_MT_FRAME_SIZE = {0x1652c33d, 0xd6b2, 0x4012, {0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d}};
static const GUID kMF_MT_FRAME_RATE = {0xc459a2e8, 0x3d2c, 0x4e44, {0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0}};
static const GUID kMF_MT_PIXEL_ASPECT_RATIO = {0xc6376a1e, 0x8d0a, 0x4027, {0xbe, 0x45, 0x6d, 0x9a, 0x0a, 0xd3, 0x9b, 0xb6}};
static const GUID kMF_MT_INTERLACE_MODE = {0xe2724bb8, 0xe676, 0x4806, {0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd}};
static const GUID kMF_MT_ALL_SAMPLES_INDEPENDENT = {0xc9173739, 0x5e56, 0x461c, {0xb7, 0x13, 0x46, 0xfb, 0x99, 0x5c, 0xb9, 0x5f}};
static const GUID kMF_MT_DEFAULT_STRIDE = {0x644b4e48, 0x1e02, 0x4516, {0xb0, 0xeb, 0xc0, 0x1c, 0xa9, 0xd4, 0x9a, 0xc6}};
static const GUID kMF_MT_AVG_BITRATE = {0x20332624, 0xfb0d, 0x4d9e, {0xbd, 0x0d, 0xcb, 0xf6, 0x78, 0x6c, 0x10, 0x2e}};
static const GUID kMF_MT_YUV_MATRIX = {0x3e23d450, 0x2c75, 0x4d25, {0xa0, 0x0e, 0xb9, 0x16, 0x70, 0xd1, 0x23, 0x27}};
static const GUID kMF_MT_VIDEO_NOMINAL_RANGE = {0xc21b8ee5, 0xb956, 0x4071, {0x8d, 0xaf, 0x32, 0x5e, 0xdf, 0x5c, 0xab, 0x11}};
static const GUID kMFMediaType_Video = {0x73646976, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}};
static const GUID kMFVideoFormat_NV12 = {0x3231564e, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}};

static const IID kIID_IUnknown = {0x00000000, 0x0000, 0x0000, {0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}};
static const IID kIID_IClassFactory = {0x00000001, 0x0000, 0x0000, {0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}};
static const IID kIID_IMFAttributes = {0x2cd2d921, 0xc447, 0x44a7, {0xa1, 0x3c, 0x4a, 0xda, 0xbf, 0xc2, 0x47, 0xe3}};
static const IID kIID_IMFActivate = {0x7fee9e9a, 0x4a89, 0x47a6, {0x89, 0x9c, 0xb6, 0xa5, 0x3a, 0x70, 0xfb, 0x67}};
static const IID kIID_IMFMediaEventGenerator = {0x2cd0bd52, 0xbcd5, 0x4b89, {0xb6, 0x2c, 0xea, 0xdc, 0x0c, 0x03, 0x1e, 0x7d}};
static const IID kIID_IMFMediaSource = {0x279a808d, 0xaec7, 0x40c8, {0x9c, 0x6b, 0xa6, 0xb4, 0x92, 0xc7, 0x8a, 0x66}};
static const IID kIID_IMFMediaSourceEx = {0x3c9b2eb9, 0x86d5, 0x4514, {0xa3, 0x94, 0xf5, 0x66, 0x64, 0xf9, 0xf0, 0xd8}};
static const IID kIID_IMFGetService = {0xfa993888, 0x4383, 0x415a, {0xa9, 0x30, 0xdd, 0x47, 0x2a, 0x8c, 0xf6, 0xf7}};
static const IID kIID_IMFMediaStream = {0xd182108f, 0x4ec6, 0x443f, {0xaa, 0x42, 0xa7, 0x11, 0x06, 0xec, 0x82, 0x5f}};
static const IID kIID_IMFMediaStream2 = {0xc5bc37d6, 0x75c7, 0x46a1, {0xa1, 0x32, 0x81, 0xb5, 0xf7, 0x23, 0xc2, 0x0f}};
static const IID kIID_IMFSampleAllocatorControl = {0xda62b958, 0x3a38, 0x4a97, {0xbd, 0x27, 0x14, 0x9c, 0x64, 0x0c, 0x07, 0x71}};
static const IID kIID_IMFVideoSampleAllocatorEx = {0x545b3a48, 0x3283, 0x4f62, {0x86, 0x6f, 0xa6, 0x2d, 0x8f, 0x59, 0x8f, 0x9f}};
static const IID kIID_IMF2DBuffer = {0x7dc9d5f9, 0x9ed9, 0x44ec, {0x9b, 0xbf, 0x06, 0x00, 0xbb, 0x58, 0x9f, 0xbb}};
static const IID kIID_IKsControl = {0x28f54685, 0x06fd, 0x11d2, {0xb2, 0x7a, 0x00, 0xa0, 0xc9, 0x22, 0x31, 0x96}};

enum FaiAllocatorUsage { kUsesProvidedAllocator = 0, kUsesCustomAllocator = 1, kDoesNotAllocate = 2 };

struct IMFSampleAllocatorControl : public IUnknown {
  virtual HRESULT STDMETHODCALLTYPE SetDefaultAllocator(DWORD dwOutputStreamID, IUnknown* pAllocator) = 0;
  virtual HRESULT STDMETHODCALLTYPE GetAllocatorUsage(DWORD dwOutputStreamID, DWORD* pdwInputStreamID, int* peUsage) = 0;
};

// IKsControl (camera properties). The MinGW ks.h only declares it for kernel code.
struct IFaiKsControl : public IUnknown {
  virtual LONG STDMETHODCALLTYPE KsProperty(void* Property, ULONG PropertyLength, void* PropertyData, ULONG DataLength, ULONG* BytesReturned) = 0;
  virtual LONG STDMETHODCALLTYPE KsMethod(void* Method, ULONG MethodLength, void* MethodData, ULONG DataLength, ULONG* BytesReturned) = 0;
  virtual LONG STDMETHODCALLTYPE KsEvent(void* Event, ULONG EventLength, void* EventData, ULONG DataLength, ULONG* BytesReturned) = 0;
};

struct IMFMediaStream2 : public IMFMediaStream {
  virtual HRESULT STDMETHODCALLTYPE SetStreamState(MF_STREAM_STATE value) = 0;
  virtual HRESULT STDMETHODCALLTYPE GetStreamState(MF_STREAM_STATE* value) = 0;
};

struct IFaiSensorProfile : public IUnknown {
  virtual HRESULT STDMETHODCALLTYPE GetProfileId(void* pId) = 0;
  virtual HRESULT STDMETHODCALLTYPE AddProfileFilter(UINT32 StreamId, LPCWSTR wzFilterSetString) = 0;
  virtual HRESULT STDMETHODCALLTYPE IsMediaTypeSupported(UINT32 StreamId, IMFMediaType* pMediaType, BOOL* pfSupported) = 0;
  virtual HRESULT STDMETHODCALLTYPE AddBlockedControl(LPCWSTR wzBlockedControl) = 0;
};

struct IFaiSensorProfileCollection : public IUnknown {
  virtual DWORD STDMETHODCALLTYPE GetProfileCount() = 0;
  virtual HRESULT STDMETHODCALLTYPE GetProfile(DWORD Index, IFaiSensorProfile** ppProfile) = 0;
  virtual HRESULT STDMETHODCALLTYPE AddProfile(IFaiSensorProfile* pProfile) = 0;
};

struct IFaiVirtualCamera : public IMFAttributes {
  virtual HRESULT STDMETHODCALLTYPE AddDeviceSourceInfo(LPCWSTR DeviceSourceInfo) = 0;
  virtual HRESULT STDMETHODCALLTYPE AddProperty(const void* pKey, ULONG Type, const BYTE* pbData, ULONG cbData) = 0;
  virtual HRESULT STDMETHODCALLTYPE AddRegistryEntry(LPCWSTR EntryName, LPCWSTR SubkeyPath, DWORD dwRegType, const BYTE* pbData, ULONG cbData) = 0;
  virtual HRESULT STDMETHODCALLTYPE Start(IMFAsyncCallback* pCallback) = 0;
  virtual HRESULT STDMETHODCALLTYPE Stop() = 0;
  virtual HRESULT STDMETHODCALLTYPE Remove() = 0;
  virtual HRESULT STDMETHODCALLTYPE GetMediaSource(IMFMediaSource** ppMediaSource) = 0;
  virtual HRESULT STDMETHODCALLTYPE SendCameraProperty(REFGUID propertySet, ULONG propertyId, ULONG propertyFlags, void* propertyPayload, ULONG propertyPayloadLength, void* data, ULONG dataLength, ULONG* dataWritten) = 0;
  virtual HRESULT STDMETHODCALLTYPE CreateSyncEvent(REFGUID kseventSet, ULONG kseventId, ULONG kseventFlags, HANDLE eventHandle, void** cameraSyncObject) = 0;
  virtual HRESULT STDMETHODCALLTYPE CreateSyncSemaphore(REFGUID kseventSet, ULONG kseventId, ULONG kseventFlags, HANDLE semaphoreHandle, LONG semaphoreAdjustment, void** cameraSyncObject) = 0;
  virtual HRESULT STDMETHODCALLTYPE Shutdown() = 0;
};

typedef HRESULT(WINAPI* PFN_MFCreateVirtualCamera)(int type, int lifetime, int access, LPCWSTR friendlyName, LPCWSTR sourceId, const GUID* categories, ULONG categoryCount, IFaiVirtualCamera** virtualCamera);
typedef HRESULT(WINAPI* PFN_MFCreateSensorProfile)(REFGUID ProfileType, UINT32 ProfileIndex, LPCWSTR Constraints, IFaiSensorProfile** ppProfile);
typedef HRESULT(WINAPI* PFN_MFCreateSensorProfileCollection)(IFaiSensorProfileCollection** ppSensorProfile);

// ------------------------------------------------------------------------------------------------
// Picture size and timing

static const UINT32 kW = 1280, kH = 720;               // what FAI DeskLink sends
static const UINT32 kFrameBytes = kW * kH * 3 / 2;      // NV12
static const LONGLONG kFrame100ns = 333333;            // 30 frames per second
static const USHORT kFeedPort = 24803;                  // FAI DeskLink, 127.0.0.1 only

static HMODULE g_module;
static struct {
  CRITICAL_SECTION cs;
  HANDLE thread = nullptr, stop = nullptr, ready = nullptr;
  HRESULT hr = S_OK;
  wchar_t name[128];
} g_cam;
static volatile LONG g_objects;  // live COM objects, for DllCanUnloadNow

template <class T> static void SafeRelease(T*& p) {
  if (p) {
    p->Release();
    p = nullptr;
  }
}

struct Lock {
  CRITICAL_SECTION* cs;
  explicit Lock(CRITICAL_SECTION* c) : cs(c) { EnterCriticalSection(cs); }
  ~Lock() { LeaveCriticalSection(cs); }
};

// ------------------------------------------------------------------------------------------------
// Feed: one connection to FAI DeskLink per process while at least one stream runs.

static struct Feed {
  CRITICAL_SECTION cs;
  BYTE* frame = nullptr;      // latest 1280x720 NV12 picture (nullptr = none yet)
  BYTE* spare = nullptr;
  ULONGLONG at = 0;           // GetTickCount64 of the latest picture
  LONG users = 0;             // running streams
  HANDLE thread = nullptr;
  volatile LONG stop = 0;
  SOCKET sock = INVALID_SOCKET;
} g_feed;

static bool RecvAll(SOCKET s, BYTE* p, int n) {
  while (n > 0) {
    int r = recv(s, (char*)p, n, 0);
    if (r <= 0) return false;
    p += r;
    n -= r;
  }
  return true;
}

static DWORD WINAPI FeedThread(void*) {
  WSADATA wsa;
  if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) return 0;
  while (!g_feed.stop) {
    SOCKET s = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (s == INVALID_SOCKET) {
      Sleep(1000);
      continue;
    }
    sockaddr_in a = {};
    a.sin_family = AF_INET;
    a.sin_port = htons(kFeedPort);
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    {
      Lock l(&g_feed.cs);
      g_feed.sock = s;
    }
    bool ok = !g_feed.stop && connect(s, (sockaddr*)&a, sizeof(a)) == 0;
    if (ok) {
      // hello: who we are and which process uses the camera (shown in FAI DeskLink's log)
      char hello[64];
      int n = wsprintfA(hello, "FAIVCAM1 %lu\n", GetCurrentProcessId());
      ok = send(s, hello, n, 0) == n;
    }
    while (ok && !g_feed.stop) {
      uint32_t hdr[4];  // magic, width, height, length (little endian)
      if (!RecvAll(s, (BYTE*)hdr, sizeof(hdr))) break;
      if (hdr[0] != 0x31465646 /* "FVF1" */ || hdr[1] != kW || hdr[2] != kH || hdr[3] != kFrameBytes) break;
      BYTE* buf;
      {
        Lock l(&g_feed.cs);
        if (!g_feed.spare) g_feed.spare = (BYTE*)HeapAlloc(GetProcessHeap(), 0, kFrameBytes);
        buf = g_feed.spare;
        g_feed.spare = nullptr;
      }
      if (!buf || !RecvAll(s, buf, (int)kFrameBytes)) {
        Lock l(&g_feed.cs);
        if (buf && !g_feed.spare) g_feed.spare = buf;
        else if (buf) HeapFree(GetProcessHeap(), 0, buf);
        break;
      }
      Lock l(&g_feed.cs);
      g_feed.spare = g_feed.frame;
      g_feed.frame = buf;
      g_feed.at = GetTickCount64();
    }
    {
      Lock l(&g_feed.cs);
      g_feed.sock = INVALID_SOCKET;
    }
    closesocket(s);
    for (int i = 0; i < 10 && !g_feed.stop; i++) Sleep(100);  // FAI DeskLink not running yet: retry
  }
  WSACleanup();
  return 0;
}

static void FeedAddUser() {
  Lock l(&g_feed.cs);
  if (g_feed.users++ == 0) {
    g_feed.stop = 0;
    g_feed.thread = CreateThread(nullptr, 0, FeedThread, nullptr, 0, nullptr);
  }
}

static void FeedRemoveUser() {
  HANDLE t = nullptr;
  {
    Lock l(&g_feed.cs);
    if (g_feed.users <= 0 || --g_feed.users > 0) return;
    g_feed.stop = 1;
    if (g_feed.sock != INVALID_SOCKET) shutdown(g_feed.sock, SD_BOTH);  // wakes a blocked recv
    t = g_feed.thread;
    g_feed.thread = nullptr;
  }
  if (t) {
    WaitForSingleObject(t, 5000);
    CloseHandle(t);
  }
  Lock l(&g_feed.cs);
  g_feed.at = 0;  // the next app starts from the "waiting" picture, not an old one
}

// CopyPicture writes the latest picture (or a dark "waiting" picture) as NV12 w x h.
static void CopyPicture(BYTE* dst, LONG pitch, UINT32 w, UINT32 h) {
  Lock l(&g_feed.cs);
  const BYTE* src = (g_feed.frame && g_feed.at && GetTickCount64() - g_feed.at < 5000) ? g_feed.frame : nullptr;
  BYTE* uvDst = dst + (size_t)pitch * h;
  if (!src) {
    for (UINT32 y = 0; y < h; y++) memset(dst + (size_t)y * pitch, 28, w);
    for (UINT32 y = 0; y < h / 2; y++) memset(uvDst + (size_t)y * pitch, 128, w);
    return;
  }
  const BYTE* uvSrc = src + (size_t)kW * kH;
  if (w == kW && h == kH) {
    for (UINT32 y = 0; y < h; y++) memcpy(dst + (size_t)y * pitch, src + (size_t)y * kW, w);
    for (UINT32 y = 0; y < h / 2; y++) memcpy(uvDst + (size_t)y * pitch, uvSrc + (size_t)y * kW, w);
    return;
  }
  // smaller size (640x360): average 2x2 for brightness, take every other colour pair
  UINT32 sx = kW / w, sy = kH / h;
  for (UINT32 y = 0; y < h; y++) {
    const BYTE* r0 = src + (size_t)(y * sy) * kW;
    const BYTE* r1 = r0 + kW;
    BYTE* d = dst + (size_t)y * pitch;
    for (UINT32 x = 0; x < w; x++) {
      UINT32 i = x * sx;
      d[x] = (BYTE)((r0[i] + r0[i + 1] + r1[i] + r1[i + 1] + 2) >> 2);
    }
  }
  for (UINT32 y = 0; y < h / 2; y++) {
    const BYTE* r = uvSrc + (size_t)(y * sy) * kW;
    BYTE* d = uvDst + (size_t)y * pitch;
    for (UINT32 x = 0; x < w / 2; x++) {
      d[2 * x] = r[2 * x * sx];
      d[2 * x + 1] = r[2 * x * sx + 1];
    }
  }
}

// ------------------------------------------------------------------------------------------------
// IMFAttributes forwarding, shared by the activator, the source and the stream

#define FAI_FORWARD_ATTRIBUTES(A)                                                                                                  \
  STDMETHODIMP GetItem(REFGUID k, PROPVARIANT* v) override { return A->GetItem(k, v); }                                            \
  STDMETHODIMP GetItemType(REFGUID k, MF_ATTRIBUTE_TYPE* t) override { return A->GetItemType(k, t); }                              \
  STDMETHODIMP CompareItem(REFGUID k, REFPROPVARIANT v, BOOL* r) override { return A->CompareItem(k, v, r); }                      \
  STDMETHODIMP Compare(IMFAttributes* o, MF_ATTRIBUTES_MATCH_TYPE m, BOOL* r) override { return A->Compare(o, m, r); }             \
  STDMETHODIMP GetUINT32(REFGUID k, UINT32* v) override { return A->GetUINT32(k, v); }                                             \
  STDMETHODIMP GetUINT64(REFGUID k, UINT64* v) override { return A->GetUINT64(k, v); }                                             \
  STDMETHODIMP GetDouble(REFGUID k, double* v) override { return A->GetDouble(k, v); }                                             \
  STDMETHODIMP GetGUID(REFGUID k, GUID* v) override { return A->GetGUID(k, v); }                                                   \
  STDMETHODIMP GetStringLength(REFGUID k, UINT32* n) override { return A->GetStringLength(k, n); }                                 \
  STDMETHODIMP GetString(REFGUID k, LPWSTR v, UINT32 n, UINT32* l) override { return A->GetString(k, v, n, l); }                   \
  STDMETHODIMP GetAllocatedString(REFGUID k, LPWSTR* v, UINT32* l) override { return A->GetAllocatedString(k, v, l); }             \
  STDMETHODIMP GetBlobSize(REFGUID k, UINT32* n) override { return A->GetBlobSize(k, n); }                                         \
  STDMETHODIMP GetBlob(REFGUID k, UINT8* b, UINT32 n, UINT32* l) override { return A->GetBlob(k, b, n, l); }                       \
  STDMETHODIMP GetAllocatedBlob(REFGUID k, UINT8** b, UINT32* n) override { return A->GetAllocatedBlob(k, b, n); }                 \
  STDMETHODIMP GetUnknown(REFGUID k, REFIID i, LPVOID* p) override { return A->GetUnknown(k, i, p); }                              \
  STDMETHODIMP SetItem(REFGUID k, REFPROPVARIANT v) override { return A->SetItem(k, v); }                                          \
  STDMETHODIMP DeleteItem(REFGUID k) override { return A->DeleteItem(k); }                                                         \
  STDMETHODIMP DeleteAllItems() override { return A->DeleteAllItems(); }                                                           \
  STDMETHODIMP SetUINT32(REFGUID k, UINT32 v) override { return A->SetUINT32(k, v); }                                              \
  STDMETHODIMP SetUINT64(REFGUID k, UINT64 v) override { return A->SetUINT64(k, v); }                                              \
  STDMETHODIMP SetDouble(REFGUID k, double v) override { return A->SetDouble(k, v); }                                              \
  STDMETHODIMP SetGUID(REFGUID k, REFGUID v) override { return A->SetGUID(k, v); }                                                 \
  STDMETHODIMP SetString(REFGUID k, LPCWSTR v) override { return A->SetString(k, v); }                                             \
  STDMETHODIMP SetBlob(REFGUID k, const UINT8* b, UINT32 n) override { return A->SetBlob(k, b, n); }                               \
  STDMETHODIMP SetUnknown(REFGUID k, IUnknown* u) override { return A->SetUnknown(k, u); }                                         \
  STDMETHODIMP LockStore() override { return A->LockStore(); }                                                                     \
  STDMETHODIMP UnlockStore() override { return A->UnlockStore(); }                                                                 \
  STDMETHODIMP GetCount(UINT32* n) override { return A->GetCount(n); }                                                             \
  STDMETHODIMP GetItemByIndex(UINT32 i, GUID* k, PROPVARIANT* v) override { return A->GetItemByIndex(i, k, v); }                   \
  STDMETHODIMP CopyAllItems(IMFAttributes* d) override { return A->CopyAllItems(d); }

#define FAI_REFCOUNT                                                     \
  volatile LONG m_ref = 1;                                               \
  STDMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&m_ref); } \
  STDMETHODIMP_(ULONG) Release() override {                              \
    LONG r = InterlockedDecrement(&m_ref);                               \
    if (r == 0) Destroy();                                               \
    return r;                                                            \
  }

static LONG NotFound() { return HRESULT_FROM_WIN32(ERROR_SET_NOT_FOUND); }

class Source;

// ------------------------------------------------------------------------------------------------
// Stream: the one video stream of the camera

class Stream : public IMFMediaStream2, public IFaiKsControl, public IMFAttributes {
 public:
  FAI_REFCOUNT
  FAI_FORWARD_ATTRIBUTES(m_attr)

  Stream() {
    InterlockedIncrement(&g_objects);
    InitializeCriticalSection(&m_cs);
    m_wake = CreateEventW(nullptr, FALSE, FALSE, nullptr);
  }

  HRESULT Init(IMFMediaSource* source, DWORD id) {
    m_source = source;
    m_source->AddRef();
    m_id = id;
    HRESULT hr = MFCreateAttributes(&m_attr, 8);
    if (FAILED(hr)) return hr;
    m_attr->SetGUID(kMF_DEVICESTREAM_STREAM_CATEGORY, kPINNAME_VIDEO_CAPTURE);
    m_attr->SetUINT32(kMF_DEVICESTREAM_STREAM_ID, id);
    m_attr->SetUINT32(kMF_DEVICESTREAM_FRAMESERVER_SHARED, 1);
    m_attr->SetUINT32(kMF_DEVICESTREAM_ATTRIBUTE_FRAMESOURCE_TYPES, 1 /* MFFrameSourceTypes_Color */);
    if (FAILED(hr = MFCreateEventQueue(&m_queue))) return hr;
    // 1280x720 first (the default), 640x360 for apps that ask for less
    IMFMediaType* types[2] = {};
    const UINT32 sizes[2][2] = {{kW, kH}, {kW / 2, kH / 2}};
    for (int i = 0; i < 2 && SUCCEEDED(hr); i++) {
      if (FAILED(hr = MFCreateMediaType(&types[i]))) break;
      IMFMediaType* t = types[i];
      UINT32 w = sizes[i][0], h = sizes[i][1];
      t->SetGUID(kMF_MT_MAJOR_TYPE, kMFMediaType_Video);
      t->SetGUID(kMF_MT_SUBTYPE, kMFVideoFormat_NV12);
      t->SetUINT64(kMF_MT_FRAME_SIZE, ((UINT64)w << 32) | h);
      t->SetUINT64(kMF_MT_FRAME_RATE, ((UINT64)30 << 32) | 1);
      t->SetUINT64(kMF_MT_PIXEL_ASPECT_RATIO, ((UINT64)1 << 32) | 1);
      t->SetUINT32(kMF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive);
      t->SetUINT32(kMF_MT_ALL_SAMPLES_INDEPENDENT, TRUE);
      t->SetUINT32(kMF_MT_DEFAULT_STRIDE, w);
      t->SetUINT32(kMF_MT_AVG_BITRATE, w * h * 12 * 30);
      t->SetUINT32(kMF_MT_YUV_MATRIX, MFVideoTransferMatrix_BT601);
      t->SetUINT32(kMF_MT_VIDEO_NOMINAL_RANGE, MFNominalRange_16_235);
    }
    if (SUCCEEDED(hr)) hr = MFCreateStreamDescriptor(id, 2, types, &m_desc);
    if (SUCCEEDED(hr)) {
      IMFMediaTypeHandler* handler = nullptr;
      hr = m_desc->GetMediaTypeHandler(&handler);
      if (SUCCEEDED(hr)) hr = handler->SetCurrentMediaType(types[0]);
      SafeRelease(handler);
    }
    for (auto& t : types) SafeRelease(t);
    return hr;
  }

  // IUnknown
  STDMETHODIMP QueryInterface(REFIID riid, void** ppv) override {
    if (!ppv) return E_POINTER;
    if (riid == kIID_IUnknown || riid == kIID_IMFMediaEventGenerator || riid == kIID_IMFMediaStream || riid == kIID_IMFMediaStream2)
      *ppv = static_cast<IMFMediaStream2*>(this);
    else if (riid == kIID_IKsControl)
      *ppv = static_cast<IFaiKsControl*>(this);
    else if (riid == kIID_IMFAttributes)
      *ppv = static_cast<IMFAttributes*>(this);
    else {
      *ppv = nullptr;
      return E_NOINTERFACE;
    }
    AddRef();
    return S_OK;
  }

  // IMFMediaEventGenerator
  STDMETHODIMP BeginGetEvent(IMFAsyncCallback* cb, IUnknown* state) override {
    Lock l(&m_cs);
    return m_queue ? m_queue->BeginGetEvent(cb, state) : MF_E_SHUTDOWN;
  }
  STDMETHODIMP EndGetEvent(IMFAsyncResult* r, IMFMediaEvent** e) override {
    Lock l(&m_cs);
    return m_queue ? m_queue->EndGetEvent(r, e) : MF_E_SHUTDOWN;
  }
  STDMETHODIMP GetEvent(DWORD flags, IMFMediaEvent** e) override {
    IMFMediaEventQueue* q;
    {
      Lock l(&m_cs);
      if (!(q = m_queue)) return MF_E_SHUTDOWN;
      q->AddRef();
    }
    HRESULT hr = q->GetEvent(flags, e);  // may block: not under the lock
    q->Release();
    return hr;
  }
  STDMETHODIMP QueueEvent(MediaEventType met, REFGUID ext, HRESULT status, const PROPVARIANT* v) override {
    Lock l(&m_cs);
    return m_queue ? m_queue->QueueEventParamVar(met, ext, status, v) : MF_E_SHUTDOWN;
  }

  // IMFMediaStream
  STDMETHODIMP GetMediaSource(IMFMediaSource** pp) override {
    if (!pp) return E_POINTER;
    Lock l(&m_cs);
    if (!m_source) return MF_E_SHUTDOWN;
    *pp = m_source;
    m_source->AddRef();
    return S_OK;
  }
  STDMETHODIMP GetStreamDescriptor(IMFStreamDescriptor** pp) override {
    if (!pp) return E_POINTER;
    Lock l(&m_cs);
    if (!m_desc) return MF_E_SHUTDOWN;
    *pp = m_desc;
    m_desc->AddRef();
    return S_OK;
  }
  // RequestSample only queues the ask; the worker thread answers at 30 frames per second.
  STDMETHODIMP RequestSample(IUnknown* token) override {
    Lock l(&m_cs);
    if (!m_queue) return MF_E_SHUTDOWN;
    if (m_state != MF_STREAM_STATE_RUNNING) return MF_E_MEDIA_SOURCE_WRONGSTATE;
    if (m_pending >= kMaxPending) return MF_E_SAMPLEALLOCATOR_EMPTY;
    if (token) token->AddRef();
    m_tokens[m_pending++] = token;
    SetEvent(m_wake);
    return S_OK;
  }

  // IMFMediaStream2
  STDMETHODIMP SetStreamState(MF_STREAM_STATE value) override {
    if (value == m_state) return S_OK;
    switch (value) {
      case MF_STREAM_STATE_PAUSED:
        if (m_state != MF_STREAM_STATE_RUNNING) return MF_E_INVALID_STATE_TRANSITION;
        m_state = value;
        return S_OK;
      case MF_STREAM_STATE_RUNNING:
        return Start(nullptr);
      case MF_STREAM_STATE_STOPPED:
        return Stop();
      default:
        return MF_E_INVALID_STATE_TRANSITION;
    }
  }
  STDMETHODIMP GetStreamState(MF_STREAM_STATE* v) override {
    if (!v) return E_POINTER;
    *v = m_state;
    return S_OK;
  }

  // IKsControl: no camera controls (brightness, zoom...) for now
  STDMETHODIMP_(LONG) KsProperty(void*, ULONG, LPVOID, ULONG, ULONG* n) override {
    if (n) *n = 0;
    return NotFound();
  }
  STDMETHODIMP_(LONG) KsMethod(void*, ULONG, LPVOID, ULONG, ULONG* n) override {
    if (n) *n = 0;
    return NotFound();
  }
  STDMETHODIMP_(LONG) KsEvent(void*, ULONG, LPVOID, ULONG, ULONG* n) override {
    if (n) *n = 0;
    return NotFound();
  }

  // called by the source
  HRESULT SetAllocator(IUnknown* a) {
    Lock l(&m_cs);
    SafeRelease(m_alloc);
    return a ? a->QueryInterface(kIID_IMFVideoSampleAllocatorEx, (void**)&m_alloc) : E_POINTER;
  }

  HRESULT Start(IMFMediaType* type) {
    bool startFeed = false;
    {
      Lock l(&m_cs);
      if (!m_queue) return MF_E_SHUTDOWN;
      if (type) {
        UINT64 fs = 0;
        if (SUCCEEDED(type->GetUINT64(kMF_MT_FRAME_SIZE, &fs))) {
          UINT32 w = (UINT32)(fs >> 32), h = (UINT32)fs;
          if ((w == kW && h == kH) || (w == kW / 2 && h == kH / 2)) m_w = w, m_h = h;
        }
        SafeRelease(m_type);
        m_type = type;
        m_type->AddRef();
      }
      if (m_alloc) {
        m_alloc->UninitializeSampleAllocator();
        IMFMediaType* t = m_type;
        if (!t) {
          IMFMediaTypeHandler* h = nullptr;
          if (SUCCEEDED(m_desc->GetMediaTypeHandler(&h))) h->GetCurrentMediaType(&m_type);
          SafeRelease(h);
          t = m_type;
        }
        if (!t || FAILED(m_alloc->InitializeSampleAllocator(10, t))) SafeRelease(m_alloc);  // fall back to our own samples
      }
      if (m_state != MF_STREAM_STATE_RUNNING) {
        startFeed = !m_feeding;
        m_feeding = true;
        m_quit = 0;
        if (!m_worker) m_worker = CreateThread(nullptr, 0, WorkerMain, this, 0, nullptr);
      }
      m_state = MF_STREAM_STATE_RUNNING;
      m_queue->QueueEventParamVar(MEStreamStarted, GUID_NULL, S_OK, nullptr);
    }
    if (startFeed) FeedAddUser();
    return S_OK;
  }

  HRESULT Stop() {
    StopWorker();
    Lock l(&m_cs);
    if (!m_queue) return MF_E_SHUTDOWN;
    if (m_alloc) m_alloc->UninitializeSampleAllocator();
    m_state = MF_STREAM_STATE_STOPPED;
    return m_queue->QueueEventParamVar(MEStreamStopped, GUID_NULL, S_OK, nullptr);
  }

  void Shutdown() {
    StopWorker();
    Lock l(&m_cs);
    if (m_queue) m_queue->Shutdown();
    SafeRelease(m_queue);
    SafeRelease(m_alloc);
    SafeRelease(m_type);
    SafeRelease(m_desc);
    SafeRelease(m_source);  // breaks the source <-> stream reference cycle
    m_state = MF_STREAM_STATE_STOPPED;
  }

 private:
  void Destroy() { delete this; }
  ~Stream() {
    Shutdown();
    SafeRelease(m_attr);
    CloseHandle(m_wake);
    DeleteCriticalSection(&m_cs);
    InterlockedDecrement(&g_objects);
  }

  void StopWorker() {
    HANDLE t;
    bool feeding;
    {
      Lock l(&m_cs);
      t = m_worker;
      m_worker = nullptr;
      feeding = m_feeding;
      m_feeding = false;
      m_quit = 1;
      SetEvent(m_wake);
    }
    if (t) {
      WaitForSingleObject(t, 5000);
      CloseHandle(t);
    }
    {
      Lock l(&m_cs);
      for (int i = 0; i < m_pending; i++) SafeRelease(m_tokens[i]);
      m_pending = 0;
    }
    if (feeding) FeedRemoveUser();  // closes the connection: FAI DeskLink stops asking for the camera
  }

  static DWORD WINAPI WorkerMain(void* p) {
    static_cast<Stream*>(p)->Work();
    return 0;
  }

  void Work() {
    HANDLE timer = CreateWaitableTimerExW(nullptr, nullptr, 0x00000002 /* CREATE_WAITABLE_TIMER_HIGH_RESOLUTION */, TIMER_ALL_ACCESS);
    if (!timer) timer = CreateWaitableTimerW(nullptr, FALSE, nullptr);
    LONGLONG last = 0;
    for (;;) {
      WaitForSingleObject(m_wake, 100);
      for (;;) {
        IUnknown* token;
        {
          Lock l(&m_cs);
          if (m_quit) goto done;
          if (m_pending == 0) break;
          token = m_tokens[0];
          memmove(m_tokens, m_tokens + 1, sizeof(m_tokens[0]) * (m_pending - 1));
          m_pending--;
        }
        LONGLONG now = MFGetSystemTime(), due = last + kFrame100ns;
        if (last && now < due && timer) {
          LARGE_INTEGER li;
          li.QuadPart = -(due - now);  // relative, 100 ns units
          SetWaitableTimer(timer, &li, 0, nullptr, nullptr, FALSE);
          HANDLE hs[2] = {timer, m_wake};
          WaitForMultipleObjects(2, hs, FALSE, 100);
          if (m_quit) {
            SafeRelease(token);
            goto done;
          }
        }
        last = MFGetSystemTime();
        Deliver(token, last);
        SafeRelease(token);
      }
    }
  done:
    if (timer) CloseHandle(timer);
  }

  void Deliver(IUnknown* token, LONGLONG time) {
    IMFSample* sample = nullptr;
    IMFMediaBuffer* buf = nullptr;
    UINT32 w, h;
    IMFVideoSampleAllocatorEx* alloc;
    {
      Lock l(&m_cs);
      if (!m_queue || m_state != MF_STREAM_STATE_RUNNING) return;
      w = m_w, h = m_h;
      alloc = m_alloc;
      if (alloc) alloc->AddRef();
    }
    HRESULT hr = E_FAIL;
    if (alloc) {
      hr = alloc->AllocateSample(&sample);
      alloc->Release();
    }
    if (FAILED(hr)) {  // no allocator from Frame Server (or it is empty): plain memory
      SafeRelease(sample);
      hr = MFCreateSample(&sample);
      if (SUCCEEDED(hr)) hr = MFCreateMemoryBuffer(w * h * 3 / 2, &buf);
      if (SUCCEEDED(hr)) hr = sample->AddBuffer(buf);
      SafeRelease(buf);
    }
    if (SUCCEEDED(hr)) hr = sample->GetBufferByIndex(0, &buf);
    if (SUCCEEDED(hr)) {
      IMF2DBuffer* b2 = nullptr;
      BYTE* p = nullptr;
      LONG pitch = 0;
      if (SUCCEEDED(buf->QueryInterface(kIID_IMF2DBuffer, (void**)&b2)) && SUCCEEDED(b2->Lock2D(&p, &pitch)) && pitch >= (LONG)w) {
        CopyPicture(p, pitch, w, h);
        b2->Unlock2D();
      } else {
        if (p) b2->Unlock2D();
        DWORD max = 0;
        hr = buf->Lock(&p, &max, nullptr);
        if (SUCCEEDED(hr)) {
          if (max >= w * h * 3 / 2) CopyPicture(p, (LONG)w, w, h);
          buf->Unlock();
        }
      }
      SafeRelease(b2);
      buf->SetCurrentLength(w * h * 3 / 2);
    }
    SafeRelease(buf);
    if (SUCCEEDED(hr)) {
      sample->SetSampleTime(time);
      sample->SetSampleDuration(kFrame100ns);
      if (token) sample->SetUnknown(kMFSampleExtension_Token, token);
      Lock l(&m_cs);
      if (m_queue && m_state == MF_STREAM_STATE_RUNNING) m_queue->QueueEventParamUnk(MEMediaSample, GUID_NULL, S_OK, sample);
    }
    SafeRelease(sample);
  }

  static const int kMaxPending = 16;
  CRITICAL_SECTION m_cs;
  IMFAttributes* m_attr = nullptr;
  IMFMediaEventQueue* m_queue = nullptr;
  IMFStreamDescriptor* m_desc = nullptr;
  IMFMediaSource* m_source = nullptr;
  IMFVideoSampleAllocatorEx* m_alloc = nullptr;
  IMFMediaType* m_type = nullptr;
  MF_STREAM_STATE m_state = MF_STREAM_STATE_STOPPED;
  DWORD m_id = 0;
  UINT32 m_w = kW, m_h = kH;
  HANDLE m_wake = nullptr, m_worker = nullptr;
  volatile LONG m_quit = 0;
  bool m_feeding = false;
  IUnknown* m_tokens[kMaxPending] = {};
  int m_pending = 0;
};

// ------------------------------------------------------------------------------------------------
// Source: the camera device Frame Server talks to

class Source : public IMFMediaSourceEx, public IMFAttributes, public IMFGetService, public IFaiKsControl, public IMFSampleAllocatorControl {
 public:
  FAI_REFCOUNT
  FAI_FORWARD_ATTRIBUTES(m_attr)

  Source() {
    InterlockedIncrement(&g_objects);
    InitializeCriticalSection(&m_cs);
  }

  HRESULT Init(IMFAttributes* from) {
    HRESULT hr = MFCreateAttributes(&m_attr, 8);
    if (FAILED(hr)) return hr;
    if (from) from->CopyAllItems(m_attr);
    AddSensorProfiles();
    m_stream = new (std::nothrow) Stream();
    if (!m_stream) return E_OUTOFMEMORY;
    if (FAILED(hr = m_stream->Init(static_cast<IMFMediaSourceEx*>(this), 0))) return hr;
    IMFStreamDescriptor* sd = nullptr;
    if (FAILED(hr = m_stream->GetStreamDescriptor(&sd))) return hr;
    hr = MFCreatePresentationDescriptor(1, &sd, &m_pd);
    SafeRelease(sd);
    if (SUCCEEDED(hr)) hr = MFCreateEventQueue(&m_queue);
    return hr;
  }

  // IUnknown
  STDMETHODIMP QueryInterface(REFIID riid, void** ppv) override {
    if (!ppv) return E_POINTER;
    if (riid == kIID_IUnknown || riid == kIID_IMFMediaEventGenerator || riid == kIID_IMFMediaSource || riid == kIID_IMFMediaSourceEx)
      *ppv = static_cast<IMFMediaSourceEx*>(this);
    else if (riid == kIID_IMFAttributes)
      *ppv = static_cast<IMFAttributes*>(this);
    else if (riid == kIID_IMFGetService)
      *ppv = static_cast<IMFGetService*>(this);
    else if (riid == kIID_IKsControl)
      *ppv = static_cast<IFaiKsControl*>(this);
    else if (riid == kIID_IMFSampleAllocatorControl)
      *ppv = static_cast<IMFSampleAllocatorControl*>(this);
    else {
      *ppv = nullptr;
      return E_NOINTERFACE;
    }
    AddRef();
    return S_OK;
  }

  // IMFMediaEventGenerator
  STDMETHODIMP BeginGetEvent(IMFAsyncCallback* cb, IUnknown* state) override {
    Lock l(&m_cs);
    return m_queue ? m_queue->BeginGetEvent(cb, state) : MF_E_SHUTDOWN;
  }
  STDMETHODIMP EndGetEvent(IMFAsyncResult* r, IMFMediaEvent** e) override {
    Lock l(&m_cs);
    return m_queue ? m_queue->EndGetEvent(r, e) : MF_E_SHUTDOWN;
  }
  STDMETHODIMP GetEvent(DWORD flags, IMFMediaEvent** e) override {
    IMFMediaEventQueue* q;
    {
      Lock l(&m_cs);
      if (!(q = m_queue)) return MF_E_SHUTDOWN;
      q->AddRef();
    }
    HRESULT hr = q->GetEvent(flags, e);
    q->Release();
    return hr;
  }
  STDMETHODIMP QueueEvent(MediaEventType met, REFGUID ext, HRESULT status, const PROPVARIANT* v) override {
    Lock l(&m_cs);
    return m_queue ? m_queue->QueueEventParamVar(met, ext, status, v) : MF_E_SHUTDOWN;
  }

  // IMFMediaSource
  STDMETHODIMP GetCharacteristics(DWORD* c) override {
    if (!c) return E_POINTER;
    *c = MFMEDIASOURCE_IS_LIVE;
    return S_OK;
  }
  STDMETHODIMP CreatePresentationDescriptor(IMFPresentationDescriptor** pp) override {
    if (!pp) return E_POINTER;
    Lock l(&m_cs);
    return m_pd ? m_pd->Clone(pp) : MF_E_SHUTDOWN;
  }
  STDMETHODIMP Start(IMFPresentationDescriptor* pd, const GUID* timeFormat, const PROPVARIANT* startPos) override {
    if (!pd || !startPos) return E_POINTER;
    if (timeFormat && *timeFormat != GUID_NULL) return MF_E_UNSUPPORTED_TIME_FORMAT;
    Stream* stream;
    bool selected = false, wasRunning;
    IMFMediaType* type = nullptr;
    {
      Lock l(&m_cs);
      if (!m_queue || !m_stream) return MF_E_SHUTDOWN;
      stream = m_stream;
      stream->AddRef();
      DWORD n = 0;
      pd->GetStreamDescriptorCount(&n);
      for (DWORD i = 0; i < n; i++) {
        BOOL sel = FALSE;
        IMFStreamDescriptor* sd = nullptr;
        if (FAILED(pd->GetStreamDescriptorByIndex(i, &sel, &sd))) continue;
        DWORD id = 99;
        sd->GetStreamIdentifier(&id);
        if (id == 0 && sel) {
          selected = true;
          IMFMediaTypeHandler* h = nullptr;
          if (SUCCEEDED(sd->GetMediaTypeHandler(&h))) h->GetCurrentMediaType(&type);
          SafeRelease(h);
        }
        SafeRelease(sd);
      }
      MF_STREAM_STATE st = MF_STREAM_STATE_STOPPED;
      stream->GetStreamState(&st);
      wasRunning = st != MF_STREAM_STATE_STOPPED;
      if (selected) {
        m_pd->SelectStream(0);
        IUnknown* unk = static_cast<IMFMediaStream2*>(stream);
        m_queue->QueueEventParamUnk(wasRunning ? MEUpdatedStream : MENewStream, GUID_NULL, S_OK, unk);
      } else {
        m_pd->DeselectStream(0);
      }
    }
    HRESULT hr = S_OK;
    if (selected)
      hr = stream->Start(type);
    else if (wasRunning)
      hr = stream->Stop();
    SafeRelease(type);
    stream->Release();
    if (FAILED(hr)) return hr;
    PROPVARIANT t;
    PropVariantInit(&t);
    t.vt = VT_I8;
    t.hVal.QuadPart = MFGetSystemTime();
    Lock l(&m_cs);
    return m_queue ? m_queue->QueueEventParamVar(MESourceStarted, GUID_NULL, S_OK, &t) : MF_E_SHUTDOWN;
  }
  STDMETHODIMP Stop() override {
    Stream* stream;
    {
      Lock l(&m_cs);
      if (!m_queue || !m_stream) return MF_E_SHUTDOWN;
      stream = m_stream;
      stream->AddRef();
      m_pd->DeselectStream(0);
    }
    stream->Stop();
    stream->Release();
    PROPVARIANT t;
    PropVariantInit(&t);
    t.vt = VT_I8;
    t.hVal.QuadPart = MFGetSystemTime();
    Lock l(&m_cs);
    return m_queue ? m_queue->QueueEventParamVar(MESourceStopped, GUID_NULL, S_OK, &t) : MF_E_SHUTDOWN;
  }
  STDMETHODIMP Pause() override { return MF_E_INVALID_STATE_TRANSITION; }
  STDMETHODIMP Shutdown() override {
    Stream* stream;
    {
      Lock l(&m_cs);
      if (!m_queue) return MF_E_SHUTDOWN;
      m_queue->Shutdown();
      SafeRelease(m_queue);
      SafeRelease(m_pd);
      stream = m_stream;
      m_stream = nullptr;
    }
    if (stream) {
      stream->Shutdown();
      stream->Release();
    }
    return S_OK;
  }

  // IMFMediaSourceEx
  STDMETHODIMP GetSourceAttributes(IMFAttributes** pp) override {
    if (!pp) return E_POINTER;
    *pp = static_cast<IMFAttributes*>(this);
    AddRef();
    return S_OK;
  }
  STDMETHODIMP GetStreamAttributes(DWORD id, IMFAttributes** pp) override {
    if (!pp) return E_POINTER;
    *pp = nullptr;
    Lock l(&m_cs);
    if (!m_stream) return MF_E_SHUTDOWN;
    if (id != 0) return MF_E_INVALIDSTREAMNUMBER;
    return m_stream->QueryInterface(kIID_IMFAttributes, (void**)pp);
  }
  // CPU pictures only: the D3D manager is not needed for 1280x720 NV12 copies
  STDMETHODIMP SetD3DManager(IUnknown*) override { return S_OK; }

  // IMFGetService
  STDMETHODIMP GetService(REFGUID, REFIID, LPVOID* pp) override {
    if (pp) *pp = nullptr;
    return MF_E_UNSUPPORTED_SERVICE;
  }

  // IKsControl
  STDMETHODIMP_(LONG) KsProperty(void*, ULONG, LPVOID, ULONG, ULONG* n) override {
    if (n) *n = 0;
    return NotFound();
  }
  STDMETHODIMP_(LONG) KsMethod(void*, ULONG, LPVOID, ULONG, ULONG* n) override {
    if (n) *n = 0;
    return NotFound();
  }
  STDMETHODIMP_(LONG) KsEvent(void*, ULONG, LPVOID, ULONG, ULONG* n) override {
    if (n) *n = 0;
    return NotFound();
  }

  // IMFSampleAllocatorControl
  STDMETHODIMP SetDefaultAllocator(DWORD id, IUnknown* a) override {
    Lock l(&m_cs);
    if (!m_stream) return MF_E_SHUTDOWN;
    if (id != 0) return MF_E_INVALIDSTREAMNUMBER;
    return m_stream->SetAllocator(a);
  }
  STDMETHODIMP GetAllocatorUsage(DWORD id, DWORD* inId, int* usage) override {
    if (!inId || !usage) return E_POINTER;
    if (id != 0) return MF_E_INVALIDSTREAMNUMBER;
    *inId = id;
    *usage = kUsesProvidedAllocator;
    return S_OK;
  }

 private:
  void Destroy() { delete this; }
  ~Source() {
    Shutdown();
    SafeRelease(m_attr);
    DeleteCriticalSection(&m_cs);
    InterlockedDecrement(&g_objects);
  }

  // Sensor profiles tell apps such as Windows Hello / Camera which modes exist. Optional.
  void AddSensorProfiles() {
    HMODULE m = LoadLibraryW(L"mfsensorgroup.dll");
    if (!m) return;
    auto mkColl = (PFN_MFCreateSensorProfileCollection)(void*)GetProcAddress(m, "MFCreateSensorProfileCollection");
    auto mkProf = (PFN_MFCreateSensorProfile)(void*)GetProcAddress(m, "MFCreateSensorProfile");
    IFaiSensorProfileCollection* coll = nullptr;
    IFaiSensorProfile* prof = nullptr;
    if (mkColl && mkProf && SUCCEEDED(mkColl(&coll)) && SUCCEEDED(mkProf(kKSCAMERAPROFILE_Legacy, 0, nullptr, &prof)) &&
        SUCCEEDED(prof->AddProfileFilter(0, L"((RES==;FRT<=30,1;SUT==))")) && SUCCEEDED(coll->AddProfile(prof)))
      m_attr->SetUnknown(kMF_DEVICEMFT_SENSORPROFILE_COLLECTION, coll);
    SafeRelease(prof);
    SafeRelease(coll);
    FreeLibrary(m);
  }

  CRITICAL_SECTION m_cs;
  IMFAttributes* m_attr = nullptr;
  IMFMediaEventQueue* m_queue = nullptr;
  IMFPresentationDescriptor* m_pd = nullptr;
  Stream* m_stream = nullptr;
};

// ------------------------------------------------------------------------------------------------
// Activator: what CoCreateInstance(CLSID_FaiCamera) returns to Frame Server

class Activator : public IMFActivate {
 public:
  FAI_REFCOUNT
  FAI_FORWARD_ATTRIBUTES(m_attr)

  Activator() {
    InterlockedIncrement(&g_objects);
    InitializeCriticalSection(&m_cs);
  }

  HRESULT Init() {
    HRESULT hr = MFCreateAttributes(&m_attr, 4);
    if (FAILED(hr)) return hr;
    m_attr->SetUINT32(kMF_VIRTUALCAMERA_PROVIDE_ASSOCIATED_CAMERA_SOURCES, 1);
    m_attr->SetGUID(kMFT_TRANSFORM_CLSID_Attribute, CLSID_FaiCamera);
    return S_OK;
  }

  STDMETHODIMP QueryInterface(REFIID riid, void** ppv) override {
    if (!ppv) return E_POINTER;
    if (riid == kIID_IUnknown || riid == kIID_IMFAttributes || riid == kIID_IMFActivate) {
      *ppv = static_cast<IMFActivate*>(this);
      AddRef();
      return S_OK;
    }
    *ppv = nullptr;
    return E_NOINTERFACE;
  }

  STDMETHODIMP ActivateObject(REFIID riid, void** ppv) override {
    if (!ppv) return E_POINTER;
    *ppv = nullptr;
    Lock l(&m_cs);
    if (!m_source) {
      Source* s = new (std::nothrow) Source();
      if (!s) return E_OUTOFMEMORY;
      HRESULT hr = s->Init(m_attr);
      if (FAILED(hr)) {
        s->Shutdown();
        s->Release();
        return hr;
      }
      m_source = s;
    }
    return m_source->QueryInterface(riid, ppv);
  }
  STDMETHODIMP ShutdownObject() override { return S_OK; }  // Frame Server shuts the source down itself
  STDMETHODIMP DetachObject() override {
    Lock l(&m_cs);
    SafeRelease(m_source);
    return S_OK;
  }

 private:
  void Destroy() { delete this; }
  ~Activator() {
    SafeRelease(m_source);
    SafeRelease(m_attr);
    DeleteCriticalSection(&m_cs);
    InterlockedDecrement(&g_objects);
  }
  CRITICAL_SECTION m_cs;
  IMFAttributes* m_attr = nullptr;
  Source* m_source = nullptr;
};

class Factory : public IClassFactory {
 public:
  STDMETHODIMP QueryInterface(REFIID riid, void** ppv) override {
    if (!ppv) return E_POINTER;
    if (riid == kIID_IUnknown || riid == kIID_IClassFactory) {
      *ppv = static_cast<IClassFactory*>(this);
      return S_OK;
    }
    *ppv = nullptr;
    return E_NOINTERFACE;
  }
  STDMETHODIMP_(ULONG) AddRef() override { return 2; }  // static object
  STDMETHODIMP_(ULONG) Release() override { return 1; }
  STDMETHODIMP CreateInstance(IUnknown* outer, REFIID riid, void** ppv) override {
    if (!ppv) return E_POINTER;
    *ppv = nullptr;
    if (outer) return CLASS_E_NOAGGREGATION;
    Activator* a = new (std::nothrow) Activator();
    if (!a) return E_OUTOFMEMORY;
    HRESULT hr = a->Init();
    if (SUCCEEDED(hr)) hr = a->QueryInterface(riid, ppv);
    a->Release();
    return hr;
  }
  STDMETHODIMP LockServer(BOOL lock) override {
    if (lock)
      InterlockedIncrement(&g_objects);
    else
      InterlockedDecrement(&g_objects);
    return S_OK;
  }
};
static Factory g_factory;

// ------------------------------------------------------------------------------------------------
// COM exports

extern "C" BOOL WINAPI DllMain(HINSTANCE h, DWORD reason, LPVOID) {
  if (reason == DLL_PROCESS_ATTACH) {
    g_module = h;
    DisableThreadLibraryCalls(h);
    InitializeCriticalSection(&g_feed.cs);
    InitializeCriticalSection(&g_cam.cs);
  }
  return TRUE;
}

extern "C" HRESULT WINAPI DllCanUnloadNow() { return g_objects == 0 && g_feed.users == 0 ? S_OK : S_FALSE; }

extern "C" HRESULT WINAPI DllGetClassObject(REFCLSID clsid, REFIID riid, void** ppv) {
  if (!ppv) return E_POINTER;
  *ppv = nullptr;
  if (clsid != CLSID_FaiCamera) return CLASS_E_CLASSNOTAVAILABLE;
  return g_factory.QueryInterface(riid, ppv);
}

static const wchar_t kClsidKey[] = L"Software\\Classes\\CLSID\\" FAI_CLSID_STR;

// A virtual camera source must be registered in HKEY_LOCAL_MACHINE (administrator), because
// Frame Server runs as a service and does not read the user's own registry.
extern "C" HRESULT WINAPI DllRegisterServer() {
  wchar_t path[MAX_PATH];
  DWORD n = GetModuleFileNameW(g_module, path, MAX_PATH);
  if (n == 0 || n >= MAX_PATH) return HRESULT_FROM_WIN32(GetLastError());
  HKEY k;
  LONG r = RegCreateKeyExW(HKEY_LOCAL_MACHINE, kClsidKey, 0, nullptr, 0, KEY_WRITE, nullptr, &k, nullptr);
  if (r != ERROR_SUCCESS) return HRESULT_FROM_WIN32(r);
  const wchar_t name[] = L"FAI DeskLink Camera";
  RegSetValueExW(k, nullptr, 0, REG_SZ, (const BYTE*)name, sizeof(name));
  HKEY s;
  r = RegCreateKeyExW(k, L"InprocServer32", 0, nullptr, 0, KEY_WRITE, nullptr, &s, nullptr);
  if (r == ERROR_SUCCESS) {
    const wchar_t both[] = L"Both";
    r = RegSetValueExW(s, nullptr, 0, REG_SZ, (const BYTE*)path, (n + 1) * sizeof(wchar_t));
    if (r == ERROR_SUCCESS) r = RegSetValueExW(s, L"ThreadingModel", 0, REG_SZ, (const BYTE*)both, sizeof(both));
    RegCloseKey(s);
  }
  RegCloseKey(k);
  return HRESULT_FROM_WIN32(r);
}

extern "C" HRESULT WINAPI DllUnregisterServer() {
  LONG r = RegDeleteTreeW(HKEY_LOCAL_MACHINE, kClsidKey);
  return (r == ERROR_SUCCESS || r == ERROR_FILE_NOT_FOUND) ? S_OK : HRESULT_FROM_WIN32(r);
}

// ------------------------------------------------------------------------------------------------
// Exports for FAI DeskLink: add the camera for this user while the app runs.
// MFCreateVirtualCamera's objects want a COM apartment that lives as long as the camera, so a
// small thread owns it.


static DWORD WINAPI CamThread(void*) {
  HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
  bool co = SUCCEEDED(hr);
  bool mf = false;
  IFaiVirtualCamera* cam = nullptr;
  if (SUCCEEDED(hr)) mf = SUCCEEDED(hr = MFStartup(MF_VERSION, MFSTARTUP_LITE));
  if (SUCCEEDED(hr)) {
    HMODULE m = LoadLibraryW(L"mfsensorgroup.dll");
    auto create = m ? (PFN_MFCreateVirtualCamera)(void*)GetProcAddress(m, "MFCreateVirtualCamera") : nullptr;
    if (!create) {
      hr = HRESULT_FROM_WIN32(ERROR_OLD_WIN_VERSION);  // Windows 10 or older Windows 11
    } else {
      hr = create(0 /* SoftwareCameraSource */, 0 /* Session: removed when FAI DeskLink exits */, 0 /* CurrentUser */, g_cam.name,
                  FAI_CLSID_STR, nullptr, 0, &cam);
      if (SUCCEEDED(hr)) hr = cam->Start(nullptr);
    }
  }
  g_cam.hr = hr;
  SetEvent(g_cam.ready);
  if (SUCCEEDED(hr)) WaitForSingleObject(g_cam.stop, INFINITE);
  if (cam) {
    cam->Remove();  // not Shutdown: that would shut the source down twice (see VCamSample)
    cam->Release();
  }
  if (mf) MFShutdown();
  if (co) CoUninitialize();
  return 0;
}

extern "C" __declspec(dllexport) int WINAPI FaiVcamVersion() { return 1; }

// FaiVcamStart adds "name" as a camera for this user. S_OK when it is there.
extern "C" __declspec(dllexport) HRESULT WINAPI FaiVcamStart(LPCWSTR name) {
  Lock l(&g_cam.cs);
  if (g_cam.thread) return S_FALSE;  // already running
  lstrcpynW(g_cam.name, name && *name ? name : L"FAI DeskLink Camera", 128);
  g_cam.stop = CreateEventW(nullptr, TRUE, FALSE, nullptr);
  g_cam.ready = CreateEventW(nullptr, TRUE, FALSE, nullptr);
  g_cam.thread = CreateThread(nullptr, 0, CamThread, nullptr, 0, nullptr);
  if (!g_cam.thread) return HRESULT_FROM_WIN32(GetLastError());
  WaitForSingleObject(g_cam.ready, 30000);
  HRESULT hr = g_cam.hr;
  if (FAILED(hr)) {
    WaitForSingleObject(g_cam.thread, 5000);
    CloseHandle(g_cam.thread);
    CloseHandle(g_cam.stop);
    CloseHandle(g_cam.ready);
    g_cam.thread = g_cam.stop = g_cam.ready = nullptr;
  }
  return hr;
}

extern "C" __declspec(dllexport) HRESULT WINAPI FaiVcamStop() {
  Lock l(&g_cam.cs);
  if (!g_cam.thread) return S_FALSE;
  SetEvent(g_cam.stop);
  WaitForSingleObject(g_cam.thread, 10000);
  CloseHandle(g_cam.thread);
  CloseHandle(g_cam.stop);
  CloseHandle(g_cam.ready);
  g_cam.thread = g_cam.stop = g_cam.ready = nullptr;
  return S_OK;
}
