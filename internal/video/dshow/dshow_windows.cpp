// 复制自 github.com/pion/mediadevices v0.10.0 的
// pkg/driver/camera/camera_windows.cpp（MIT License, Copyright (c) 2018-2020 Pion）。
// 改动：SampleCB / BufferCB 补上 STDMETHODCALLTYPE —— 详见 dshow_windows.hpp。
#include <iostream>
#include <unistd.h>

#include <dshow.h>
#include <dvdmedia.h>
#include <qedit.h>
#include <mmsystem.h>

#include "dshow_windows.hpp"
#include "_cgo_export.h"

static const uint32_t FOURCC_NV12 = 0x3231564E;  // 'NV12'
static const uint32_t FOURCC_YUY2 = 0x32595559;  // 'YUY2'
static const uint32_t FOURCC_RGB24 = 0xE436EB7D; // MEDIASUBTYPE_RGB24
static const uint32_t FOURCC_RGB32 = 0xE436EB7E; // MEDIASUBTYPE_RGB32

// formatRank 像素格式优先级（越小越优先）：NV12 → YUY2 → RGB24 → RGB32。
// NV12/YUY2 是原生 YUV，省一次色彩空间转换；RGB 只作兼容兜底
//（OBS 等虚拟摄像头常常只给 RGB）。
static int formatRank(uint32_t fcc)
{
  switch (fcc)
  {
  case FOURCC_NV12:
    return 0;
  case FOURCC_YUY2:
    return 1;
  case FOURCC_RGB24:
    return 2;
  case FOURCC_RGB32:
    return 3;
  }
  return 99;
}

// calcStride 计算每行字节数（含行尾填充）。biSizeImage 可用时以它为准
//（驱动实际写出的行宽可能比"对齐后的最小宽度"更大），否则按紧密排列。
static int calcStride(int width, int height, uint32_t fcc, LONG biSizeImage)
{
  switch (fcc)
  {
  case FOURCC_NV12:
    // Y 平面：biSizeImage = strideY * height * 3 / 2
    if (biSizeImage > 0 && height > 0)
    {
      int s = (int)((LONGLONG)biSizeImage * 2 / 3 / height);
      if (s >= width)
        return s;
    }
    return width;
  case FOURCC_YUY2:
    if (biSizeImage > 0 && height > 0)
    {
      int s = (int)(biSizeImage / height);
      if (s >= width * 2)
        return s;
    }
    return width * 2;
  case FOURCC_RGB24:
    if (biSizeImage > 0 && height > 0)
    {
      int s = (int)(biSizeImage / height);
      if (s >= width * 3)
        return s;
      return width * 3;
    }
    return (width * 3 + 3) & ~3;
  case FOURCC_RGB32:
    if (biSizeImage > 0 && height > 0)
    {
      int s = (int)(biSizeImage / height);
      if (s >= width * 4)
        return s;
      return width * 4;
    }
    return width * 4;
  }
  return width * 4;
}

// freeMediaType frees an AM_MEDIA_TYPE* allocated by GetStreamCaps.
static void freeMediaType(AM_MEDIA_TYPE* mt)
{
  if (mt->cbFormat != 0)
    CoTaskMemFree(mt->pbFormat);
  if (mt->pUnk != nullptr)
    mt->pUnk->Release();
  CoTaskMemFree(mt);
}


imageProp* getProp(camera* cam, int i)
{
  return &cam->props[i];
}

char* getName(cameraList* list, int i)
{
  return list->name[i];
}

char* getFriendlyName(cameraList* list, int i)
{
  return list->friendlyName[i];
}


// printErr shows string representation of HRESULT.
// This is for debugging.
void printErr(HRESULT hr)
{
  char buf[128];
  AMGetErrorTextA(hr, buf, 128);
  fprintf(stderr, "%s\n", buf);
}

// getCameraName returns the display name (device path) of the device.
// returned pointer must be released by free() after use.
char* getCameraName(IMoniker* moniker)
{
  LPOLESTR name;
  if (FAILED(moniker->GetDisplayName(nullptr, nullptr, &name)))
    return nullptr;

  std::string nameStr = utf16Decode(name);
  char* ret = (char*)malloc(nameStr.size() + 1);
  memcpy(ret, nameStr.c_str(), nameStr.size() + 1);

  LPMALLOC comalloc;
  CoGetMalloc(1, &comalloc);
  comalloc->Free(name);

  return ret;
}

// getDeviceFriendlyName returns the human-readable name of the device via IPropertyBag.
// Returns nullptr if the friendly name is not available.
// returned pointer must be released by free() after use.
static char* getDeviceFriendlyName(IMoniker* moniker)
{
  IPropertyBag* propBag = nullptr;
  if (FAILED(moniker->BindToStorage(0, 0, IID_IPropertyBag, (void**)&propBag)))
    return nullptr;

  VARIANT varName;
  VariantInit(&varName);
  if (FAILED(propBag->Read(L"FriendlyName", &varName, 0)))
  {
    VariantClear(&varName);
    propBag->Release();
    return nullptr;
  }

  if (varName.vt != VT_BSTR || varName.bstrVal == nullptr)
  {
    VariantClear(&varName);
    propBag->Release();
    return nullptr;
  }

  std::string nameStr = utf16Decode(varName.bstrVal);
  VariantClear(&varName);
  propBag->Release();

  char* ret = (char*)malloc(nameStr.size() + 1);
  memcpy(ret, nameStr.c_str(), nameStr.size() + 1);
  return ret;
}

// listCamera stores information of the devices to cameraList*.
int listCamera(cameraList* list, const char** errstr)
{
  ICreateDevEnum* sysDevEnum = nullptr;
  IEnumMoniker* enumMon = nullptr;

  if (FAILED(CoCreateInstance(
          CLSID_SystemDeviceEnum, nullptr, CLSCTX_INPROC,
          IID_ICreateDevEnum, (void**)&sysDevEnum)))
  {
    *errstr = errEnumDevice;
    goto fail;
  }

  if (FAILED(sysDevEnum->CreateClassEnumerator(
          CLSID_VideoInputDeviceCategory, &enumMon, 0)))
  {
    *errstr = errEnumDevice;
    goto fail;
  }

  safeRelease(&sysDevEnum);

  if (enumMon == nullptr)
  {
    list->num = 0;
    list->name = nullptr;
    list->friendlyName = nullptr;
    return 0;
  }

  {
    IMoniker* moniker;
    list->num = 0;
    while (enumMon->Next(1, &moniker, nullptr) == S_OK)
    {
      moniker->Release();
      list->num++;
    }

    enumMon->Reset();
    list->name = new char*[list->num]();
    list->friendlyName = new char*[list->num]();

    int i = 0;
    while (enumMon->Next(1, &moniker, nullptr) == S_OK)
    {
      list->name[i] = getCameraName(moniker);
      list->friendlyName[i] = getDeviceFriendlyName(moniker);
      moniker->Release();
      i++;
    }
    list->num = i;
  }

  safeRelease(&enumMon);
  return 0;

fail:
  safeRelease(&sysDevEnum);
  safeRelease(&enumMon);
  return 1;
}

// freeCameraList frees all resources stored in cameraList*.
int freeCameraList(cameraList* list, const char** errstr)
{
  if (list->name != nullptr)
  {
    for (int i = 0; i < list->num; ++i)
    {
      free(list->name[i]);
    }
    delete[] list->name;
  }
  if (list->friendlyName != nullptr)
  {
    for (int i = 0; i < list->num; ++i)
    {
      free(list->friendlyName[i]);
    }
    delete[] list->friendlyName;
  }
  return 1;
}

// selectCamera stores pointer to the selected device IMoniker* according to the configs in camera*.
int selectCamera(camera* cam, IMoniker** monikerSelected, const char** errstr)
{
  ICreateDevEnum* sysDevEnum = nullptr;
  IEnumMoniker* enumMon = nullptr;

  if (FAILED(CoCreateInstance(
          CLSID_SystemDeviceEnum, nullptr, CLSCTX_INPROC,
          IID_ICreateDevEnum, (void**)&sysDevEnum)))
  {
    *errstr = errEnumDevice;
    goto fail;
  }

  if (FAILED(sysDevEnum->CreateClassEnumerator(
          CLSID_VideoInputDeviceCategory, &enumMon, 0)))
  {
    *errstr = errEnumDevice;
    goto fail;
  }

  safeRelease(&sysDevEnum);

  if (enumMon == nullptr)
  {
    *errstr = errEnumDevice;
    return 0;
  }

  {
    IMoniker* moniker;
    while (enumMon->Next(1, &moniker, nullptr) == S_OK)
    {
      char* name = getCameraName(moniker);
      if (strcmp(cam->name, name) != 0)
      {
        free(name);
        safeRelease(&moniker);
        continue;
      }
      free(name);
      *monikerSelected = moniker;
      safeRelease(&enumMon);
      return 1;
    }
  }

  safeRelease(&enumMon);
  return 0;

fail:
  safeRelease(&sysDevEnum);
  safeRelease(&enumMon);
  return 1;
}

// listResolution stores list of the device to camera*.
int listResolution(camera* cam, const char** errstr)
{
  cam->props = nullptr;

  IMoniker* moniker = nullptr;
  IBaseFilter* captureFilter = nullptr;
  ICaptureGraphBuilder2* captureGraph = nullptr;
  IAMStreamConfig* config = nullptr;
  IPin* src = nullptr;

  if (!selectCamera(cam, &moniker, errstr))
  {
    goto fail;
  }

  moniker->BindToObject(0, 0, IID_IBaseFilter, (void**)&captureFilter);
  safeRelease(&moniker);

  src = getPin(captureFilter, PINDIR_OUTPUT);
  if (src == nullptr)
  {
    *errstr = errGetConfig;
    goto fail;
  }

  // Getting IAMStreamConfig is stub on Wine. Requires real Windows.
  if (FAILED(src->QueryInterface(
          IID_IAMStreamConfig, (void**)&config)))
  {
    *errstr = errGetConfig;
    goto fail;
  }
  safeRelease(&src);

  {
    int count = 0, size = 0;
    if (FAILED(config->GetNumberOfCapabilities(&count, &size)))
    {
      *errstr = errGetConfig;
      goto fail;
    }
    cam->props = new imageProp[count];

    int iProp = 0;
    for (int i = 0; i < count; ++i)
    {
      VIDEO_STREAM_CONFIG_CAPS caps;
      AM_MEDIA_TYPE* mediaType;
      if (FAILED(config->GetStreamCaps(i, &mediaType, (BYTE*)&caps)))
        continue;

      if (mediaType->majortype != MEDIATYPE_Video ||
          mediaType->pbFormat == nullptr)
      {
        freeMediaType(mediaType);
        continue;
      }

      BITMAPINFOHEADER* bmi = nullptr;
      if (mediaType->formattype == FORMAT_VideoInfo)
      {
        bmi = &((VIDEOINFOHEADER*)mediaType->pbFormat)->bmiHeader;
      }
      else if (mediaType->formattype == FORMAT_VideoInfo2)
      {
        bmi = &((VIDEOINFOHEADER2*)mediaType->pbFormat)->bmiHeader;
      }
      else
      {
        freeMediaType(mediaType);
        continue;
      }

      cam->props[iProp].width = bmi->biWidth < 0 ? -bmi->biWidth : bmi->biWidth;
      cam->props[iProp].height = bmi->biHeight < 0 ? -bmi->biHeight : bmi->biHeight;
      // Use subtype.Data1 for the FourCC; some drivers leave biCompression as 0.
      cam->props[iProp].fcc = mediaType->subtype.Data1;
      cam->props[iProp].stride = calcStride(
          cam->props[iProp].width, cam->props[iProp].height,
          cam->props[iProp].fcc, bmi->biSizeImage);
      cam->props[iProp].bottomUp = bmi->biHeight > 0 ? 1 : 0;
      freeMediaType(mediaType);
      iProp++;
    }
    cam->numProps = iProp;
  }
  safeRelease(&config);
  safeRelease(&captureGraph);
  safeRelease(&captureFilter);
  safeRelease(&moniker);
  return 0;

fail:
  safeRelease(&src);
  safeRelease(&config);
  safeRelease(&captureGraph);
  safeRelease(&captureFilter);
  safeRelease(&moniker);
  return 1;
}

// negotiateFormat 在设备支持的能力里挑一档，写回
// cam->width/height/fcc/stride/bottomUp，并置 cam->negotiated。
//
// 选择规则：格式上请求的 cam->fcc（非 0 且设备支持）最优先，否则按
// NV12 → YUY2 → RGB24 → RGB32；同一格式内先找与请求分辨率完全一致的，
// 没有就找最接近的（优先"不小于请求"里最小的一档，其次最大的一档）。
// 必须在 openCamera 之前调用：调用方据此决定帧缓冲区大小。
int negotiateFormat(camera* cam, const char** errstr)
{
  cam->negotiated = 0;

  if (cam->props == nullptr || cam->numProps <= 0)
  {
    if (listResolution(cam, errstr) != 0)
      return 0;
  }
  if (cam->props == nullptr || cam->numProps <= 0)
  {
    *errstr = errNoFormat;
    return 0;
  }

  const int reqW = cam->width;
  const int reqH = cam->height;
  const uint32_t reqFcc = cam->fcc;
  const long long reqArea = (long long)reqW * reqH;

  int best = -1;
  long long bestScore = 0;
  for (int i = 0; i < cam->numProps; ++i)
  {
    const imageProp* p = &cam->props[i];
    int rank = formatRank(p->fcc);
    if (rank == 99)
      continue;
    if (reqFcc != 0 && p->fcc == reqFcc)
      rank = -1;

    long long resPart;
    long long area = (long long)p->width * p->height;
    if (p->width == reqW && p->height == reqH)
      resPart = 0;
    else if (reqW > 0 && reqH > 0 && p->width >= reqW && p->height >= reqH)
      resPart = area - reqArea;                 // 够用：挑多出像素最少的
    else if (reqW > 0 && reqH > 0)
      resPart = 100000000LL + (reqArea - area); // 不够用：尽量挑最大的
    else
      resPart = area;                           // 没提要求：挑最小的

    // 格式优先级压倒分辨率差异：rank 每级 1e9，resPart 最大约 2e6
    long long score = (long long)(rank + 1) * 1000000000LL + resPart;
    if (best < 0 || score < bestScore)
    {
      best = i;
      bestScore = score;
    }
  }

  if (best < 0)
  {
    *errstr = errNoFormat;
    return 0;
  }

  cam->width = cam->props[best].width;
  cam->height = cam->props[best].height;
  cam->fcc = cam->props[best].fcc;
  cam->stride = cam->props[best].stride;
  cam->bottomUp = cam->props[best].bottomUp;
  cam->negotiated = 1;
  return 1;
}

// openCamera opens a camera and stores interface handler to camera*.
// camera* should be freed by freeCamera() after use.
int openCamera(camera* cam, const char** errstr)
{
  cam->grabber = nullptr;
  cam->mediaControl = nullptr;
  cam->callback = nullptr;

  IMoniker* moniker = nullptr;
  IGraphBuilder* graphBuilder = nullptr;
  IBaseFilter* captureFilter = nullptr;
  IMediaControl* mediaControl = nullptr;
  IBaseFilter* grabberFilter = nullptr;
  ISampleGrabber* grabber = nullptr;
  IBaseFilter* nullFilter = nullptr;
  IPin* src = nullptr;
  IPin* dst = nullptr;
  IPin* end = nullptr;
  IPin* nul = nullptr;

  if (!selectCamera(cam, &moniker, errstr))
  {
    goto fail;
  }
  moniker->BindToObject(0, 0, IID_IBaseFilter, (void**)&captureFilter);
  safeRelease(&moniker);

  if (FAILED(CoCreateInstance(
          CLSID_FilterGraph, nullptr, CLSCTX_INPROC,
          IID_IGraphBuilder, (void**)&graphBuilder)))
  {
    *errstr = errGraphBuilder;
    goto fail;
  }

  if (FAILED(graphBuilder->QueryInterface(
          IID_IMediaControl, (void**)&mediaControl)))
  {
    *errstr = errNoControl;
    goto fail;
  }

  if (FAILED(graphBuilder->AddFilter(captureFilter, L"capture")))
  {
    *errstr = errAddFilter;
    goto fail;
  }

  // 采集格式：Go 侧在分配帧缓冲区之前已经调过 negotiateFormat（缓冲区
  // 大小取决于协商结果）；没调过就在这里现场协商。
  if (!cam->negotiated)
  {
    if (!negotiateFormat(cam, errstr))
      goto fail;
  }

  // Configure the capture pin format via IAMStreamConfig so the pin
  // negotiation succeeds for both FORMAT_VideoInfo and FORMAT_VideoInfo2.
  {
    bool applied = false;
    IPin* capturePin = getPin(captureFilter, PINDIR_OUTPUT);
    if (capturePin != nullptr)
    {
      IAMStreamConfig* streamConfig = nullptr;
      if (SUCCEEDED(capturePin->QueryInterface(IID_IAMStreamConfig, (void**)&streamConfig)))
      {
        int count = 0, size = 0;
        if (SUCCEEDED(streamConfig->GetNumberOfCapabilities(&count, &size)))
        {
          for (int i = 0; i < count; ++i)
          {
            VIDEO_STREAM_CONFIG_CAPS caps;
            AM_MEDIA_TYPE* mt = nullptr;
            if (FAILED(streamConfig->GetStreamCaps(i, &mt, (BYTE*)&caps)))
              continue;

            if (mt->majortype != MEDIATYPE_Video || mt->pbFormat == nullptr)
            {
              freeMediaType(mt);
              continue;
            }

            BITMAPINFOHEADER* bmi = nullptr;
            if (mt->formattype == FORMAT_VideoInfo)
              bmi = &((VIDEOINFOHEADER*)mt->pbFormat)->bmiHeader;
            else if (mt->formattype == FORMAT_VideoInfo2)
              bmi = &((VIDEOINFOHEADER2*)mt->pbFormat)->bmiHeader;

            // biWidth/biHeight 可能是负数；比较用绝对值
            bool match = bmi != nullptr &&
                         (bmi->biWidth < 0 ? -bmi->biWidth : bmi->biWidth) == cam->width &&
                         (bmi->biHeight < 0 ? -bmi->biHeight : bmi->biHeight) == cam->height &&
                         mt->subtype.Data1 == cam->fcc;
            if (match)
            {
              applied = SUCCEEDED(streamConfig->SetFormat(mt));
              freeMediaType(mt);
              break;
            }
            freeMediaType(mt);
          }
        }
        safeRelease(&streamConfig);
      }
      safeRelease(&capturePin);
    }
    if (!applied)
    {
      *errstr = errNoFormat;
      goto fail;
    }
  }

  if (FAILED(CoCreateInstance(
          CLSID_SampleGrabber, nullptr, CLSCTX_INPROC,
          IID_IBaseFilter, (void**)&grabberFilter)))
  {
    *errstr = errGrabber;
    goto fail;
  }

  if (FAILED(grabberFilter->QueryInterface(IID_ISampleGrabber, (void**)&grabber)))
  {
    *errstr = errGrabber;
    goto fail;
  }

  {
    AM_MEDIA_TYPE mediaType;
    memset(&mediaType, 0, sizeof(mediaType));
    mediaType.majortype = MEDIATYPE_Video;
    // 必须与 SetFormat 协商出的 subtype 一致，否则 Connect 失败
    if (cam->fcc == FOURCC_NV12)
      mediaType.subtype = MEDIASUBTYPE_NV12;
    else if (cam->fcc == FOURCC_RGB24)
      mediaType.subtype = MEDIASUBTYPE_RGB24;
    else if (cam->fcc == FOURCC_RGB32)
      mediaType.subtype = MEDIASUBTYPE_RGB32;
    else
      mediaType.subtype = MEDIASUBTYPE_YUY2;
    // formattype left as GUID_NULL (wildcard) - accepts both VideoInfo and VideoInfo2
    if (FAILED(grabber->SetMediaType(&mediaType)))
    {
      *errstr = errGrabber;
      goto fail;
    }
  }

  if (FAILED(graphBuilder->AddFilter(grabberFilter, L"grabber")))
  {
    *errstr = errAddFilter;
    goto fail;
  }

  if (FAILED(CoCreateInstance(
          CLSID_NullRenderer, nullptr, CLSCTX_INPROC,
          IID_IBaseFilter, (void**)&nullFilter)))
  {
    *errstr = errTerminator;
    goto fail;
  }

  if (FAILED(graphBuilder->AddFilter(nullFilter, L"bull")))
  {
    *errstr = errAddFilter;
    goto fail;
  }

  HRESULT hr;
  src = getPin(captureFilter, PINDIR_OUTPUT);
  dst = getPin(grabberFilter, PINDIR_INPUT);
  if (src == nullptr || dst == nullptr ||
      FAILED(hr = graphBuilder->Connect(src, dst)))
  {
    *errstr = errConnectFilters;
    goto fail;
  }

  safeRelease(&src);
  safeRelease(&dst);

  end = getPin(grabberFilter, PINDIR_OUTPUT);
  nul = getPin(nullFilter, PINDIR_INPUT);
  if (end == nullptr || nul == nullptr ||
      FAILED(hr = graphBuilder->Connect(end, nul)))
  {
    *errstr = errConnectFilters;
    goto fail;
  }

  safeRelease(&end);
  safeRelease(&nul);

  safeRelease(&nullFilter);
  safeRelease(&captureFilter);
  safeRelease(&grabberFilter);
  safeRelease(&graphBuilder);

  {
    SampleGrabberCallback* cb = new SampleGrabberCallback(cam);
    grabber->SetCallback(cb, 1);
    cam->grabber = (void*)grabber;
    cam->mediaControl = (void*)mediaControl;
    cam->callback = (void*)cb;

    grabber->SetBufferSamples(true);
    mediaControl->Run();
  }

  return 0;

fail:
  safeRelease(&src);
  safeRelease(&dst);
  safeRelease(&end);
  safeRelease(&nul);
  safeRelease(&nullFilter);
  safeRelease(&grabber);
  safeRelease(&grabberFilter);
  safeRelease(&mediaControl);
  safeRelease(&captureFilter);
  safeRelease(&graphBuilder);
  safeRelease(&moniker);
  return 1;
}

// SampleCB is not used in this app.
HRESULT STDMETHODCALLTYPE SampleGrabberCallback::SampleCB(double sampleTime, IMediaSample* sample)
{
  return S_OK;
}

// BufferCB receives image from DirectShow.
HRESULT STDMETHODCALLTYPE SampleGrabberCallback::BufferCB(double sampleTime, BYTE* buf, LONG len)
{
  BYTE* gobuf = (BYTE*)cam_->buf;
  const int w = cam_->width;
  const int h = cam_->height;
  const int nPix = w * h;
  if (gobuf == nullptr || nPix <= 0)
    return S_OK;

  const int stride = cam_->stride > 0 ? cam_->stride : w * 2;

  // 驱动实际给的字节数必须够一整帧（RGB 与 YUV 的周长口径不同，不能写死）。
  // 不足说明驱动没按协商的格式出图：丢帧，绝不能越界读。
  LONG need;
  if (cam_->fcc == FOURCC_NV12)
    need = (LONG)stride * h * 3 / 2;
  else
    need = (LONG)stride * h;
  if (len < need)
  {
    fprintf(stderr, "Wrong frame buffer size: %ld < %ld\n", (long)len, (long)need);
    return S_OK;
  }

  if (cam_->fcc == FOURCC_NV12)
  {
    // NV12: Y 平面 + 交错的 UV 平面（UV 行宽同 Y 行），转成 I420 三平面。
    for (int y = 0; y < h; ++y)
      memcpy(gobuf + y * w, buf + y * stride, w);
    const BYTE* uv = buf + stride * h;
    int ui = nPix;
    int vi = nPix + nPix / 4;
    for (int y = 0; y < h / 2; ++y)
    {
      const BYTE* row = uv + y * stride;
      for (int x = 0; x < w / 2; ++x)
      {
        gobuf[ui++] = row[x * 2];
        gobuf[vi++] = row[x * 2 + 1];
      }
    }
  }
  else if (cam_->fcc == FOURCC_YUY2)
  {
    // YUY2: 打包的 YUYV，转成 I422 三平面（色度不降采样）。
    int yi = 0;
    int cbi = nPix;
    int cri = cbi + cbi / 2;
    for (int y = 0; y < h; ++y)
    {
      const BYTE* row = buf + y * stride;
      for (int x = 0; x < w / 2; ++x)
      {
        gobuf[yi] = row[x * 4];
        gobuf[cbi] = row[x * 4 + 1];
        gobuf[yi + 1] = row[x * 4 + 2];
        gobuf[cri] = row[x * 4 + 3];
        yi += 2;
        cbi++;
        cri++;
      }
    }
  }
  else
  {
    // RGB24 / RGB32：原样拷给 Go 侧转换。BGR 字节序、行填充、
    // 自下而上的翻转都在 Go 的 bgrToI420 里处理（转换逻辑可单测）。
    memcpy(gobuf, buf, (size_t)stride * h);
  }

  imageCallback((size_t)cam_);
  return S_OK;
}

// freeCamera closes device and frees all resources allocated by openCamera().
void freeCamera(camera* cam)
{
  if (cam->mediaControl)
    ((IMediaControl*)cam->mediaControl)->Stop();

  safeRelease((ISampleGrabber**)&cam->grabber);
  safeRelease((IMediaControl**)&cam->mediaControl);

  if (cam->callback)
  {
    ((SampleGrabberCallback*)cam->callback)->Release();
    delete ((SampleGrabberCallback*)cam->callback);
    cam->callback = nullptr;
  }

  if (cam->props)
  {
    delete[] cam->props;
    cam->props = nullptr;
  }
}

// utf16Decode returns UTF-8 string from UTF-16 string.
std::string utf16Decode(LPOLESTR olestr)
{
  std::wstring wstr(olestr);
  const int len = WideCharToMultiByte(
      CP_UTF8, 0,
      wstr.data(), (int)wstr.size(),
      nullptr, 0, nullptr, nullptr);
  std::string str(len, 0);
  WideCharToMultiByte(
      CP_UTF8, 0,
      wstr.data(), (int)wstr.size(),
      (LPSTR)str.data(), len, nullptr, nullptr);
  return str;
}

// getPin is a helper to get I/O pin of DirectShow filter.
IPin* getPin(IBaseFilter* filter, PIN_DIRECTION dir)
{
  IEnumPins* enumPins;
  if (FAILED(filter->EnumPins(&enumPins)))
    return nullptr;

  IPin* pin;
  while (enumPins->Next(1, &pin, nullptr) == S_OK)
  {
    PIN_DIRECTION d;
    pin->QueryDirection(&d);
    if (d == dir)
    {
      enumPins->Release();
      return pin;
    }
    pin->Release();
  }
  enumPins->Release();
  return nullptr;
}
