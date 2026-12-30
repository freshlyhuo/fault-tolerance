#ifndef BASE64_H
#define BASE64_H

#include <stdlib.h>
#include <stdint.h>
#include <string.h>

#ifdef __cplusplus
extern "C" {
#endif

// Encodes input data to base64.
// out: output buffer, must be large enough.
// out_len: pointer to output length.
// Returns 0 on success, non-zero on error.
char* base64_encode(const uint8_t* data, size_t len);
// Decodes base64 input data.
// out: output buffer, must be large enough.
// out_len: pointer to output length.
// Returns 0 on success, non-zero on error.
/******************************************************************
 * @brief    Base64解码
 * @param    data     Base64字符串
 * @param    len      Base64字符串长度
 * @param    out_len  输出数据长度指针
 * @return   动态分配的二进制数据，使用后需要free
 ******************************************************************/
uint8_t* base64_decode(const char* data, size_t len, size_t* out_len);
//此处似乎只使用str()版本
// uint8_t* base64_decode(const char* data, size_t len, size_t* out_len);
uint8_t* base64_decode_str(const char* data, size_t* out_len);
#ifdef __cplusplus
}
#endif

#endif // BASE64_H
