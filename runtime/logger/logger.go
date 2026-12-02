// Package logger 全局 logger（mock 版）：只保留节点用到的 Log 输出到 stdout，无文件输出。
package logger

import (
	"log"
	"os"
)

// Log 全局 logger，输出到 stdout。
var Log = log.New(os.Stdout, "", log.LstdFlags|log.Ldate)
