package restic

import (
 "bufio"
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "path"
 "strings"
 "time"
 "unicode/utf8"
)

var errStopJSONScan = errors.New("stop Restic JSON scan")

type SnapshotEntry struct {
 Name string `json:"name"`
 Path string `json:"path"`
 Type string `json:"type"`
 Size int64 `json:"size"`
 Mode uint32 `json:"mode"`
 Permissions string `json:"permissions"`
 UID uint32 `json:"uid"`
 GID uint32 `json:"gid"`
 ModTime time.Time `json:"mtime"`
}

type SnapshotPage struct {
 Entries []SnapshotEntry `json:"entries"`
 More bool `json:"more"`
}

func validBrowsePath(value string) bool {
 return strings.HasPrefix(value, "/") && path.Clean(value)==value && !strings.ContainsAny(value, "\x00\r\n")
}

// Scan JSON lines directly; the general command output buffer is intentionally
// bounded and cannot be used for large directory listings.
func (c *Client) scanJSON(ctx context.Context, args []string, visit func([]byte) error) error {
 cmd := c.command(ctx,args...)
 stdout,err:=cmd.StdoutPipe()
 if err!=nil { return err }
 var stderr limitedBuffer
 cmd.Stderr=&stderr
 if err:=cmd.Start();err!=nil { return err }
 scanner:=bufio.NewScanner(stdout)
 scanner.Buffer(make([]byte,64*1024),4<<20)
 var scanErr error
 for scanner.Scan() {
  if err:=visit(scanner.Bytes());err!=nil { scanErr=err;break }
 }
 if scanErr==nil { scanErr=scanner.Err() }
 if scanErr!=nil { _=cmd.Process.Kill();_=cmd.Wait();return scanErr }
 if err:=cmd.Wait();err!=nil { return commandError(args[0],err,stderr.String()) }
 return nil
}

func snapshotListArgs(id, directory, query string) []string {
 args:=[]string{"ls","--json"}
 if query!="" { args=append(args,"--recursive") }
 args=append(args,id)
 return append(args,directory)
}

func appendSnapshotEntry(result *SnapshotPage, entry SnapshotEntry, directory, query string, seen *int, offset int) error {
 if entry.Path=="" || entry.Path==directory { return nil }
 if query=="" && path.Dir(entry.Path)!=directory { return nil }
 if query!="" && !strings.Contains(strings.ToLower(entry.Path),strings.ToLower(query)) { return nil }
 *seen = *seen + 1
 if *seen<=offset { return nil }
 if len(result.Entries)>=250 { result.More=true;return errStopJSONScan }
 result.Entries=append(result.Entries,entry)
 return nil
}

func (c *Client) ListEntries(ctx context.Context,id, directory, query string,offset int) (SnapshotPage,error) {
 result:=SnapshotPage{Entries:[]SnapshotEntry{}}
 if !validSnapshotID(id)||!validBrowsePath(directory)||offset<0 { return result,fmt.Errorf("invalid snapshot listing request") }
 seen:=0
 err:=c.scanJSON(ctx,snapshotListArgs(id,directory,query),func(line []byte) error {
  var entry SnapshotEntry
  if err:=json.Unmarshal(line,&entry);err!=nil { return err }
  return appendSnapshotEntry(&result,entry,directory,query,&seen,offset)
 })
 if errors.Is(err,errStopJSONScan) { err=nil }
 return result,err
}

func (c *Client) DumpPath(ctx context.Context,id,filename string,out io.Writer) error {
 if !validSnapshotID(id)||!validBrowsePath(filename)||out==nil { return fmt.Errorf("invalid snapshot file request") }
 cmd:=c.command(ctx,"dump",id,filename)
 var stderr limitedBuffer
 cmd.Stdout=out
 cmd.Stderr=&stderr
 if err:=cmd.Run();err!=nil { return commandError("dump",err,stderr.String()) }
 return nil
}

const previewPageSize = 256 << 10
type previewBuffer struct { bytes.Buffer; skip int64; truncated bool }
func (b *previewBuffer) Write(p []byte)(int,error){
 n:=len(p)
 if b.skip>0 { k:=int64(n); if k>b.skip {k=b.skip}; b.skip-=k; p=p[int(k):] }
 remaining:=previewPageSize+4-b.Len()
 if len(p)>remaining { p=p[:remaining];b.truncated=true }
 _,_=b.Buffer.Write(p)
 if b.truncated { return 0,fmt.Errorf("preview page complete") }
 return n,nil
}
type FilePreview struct {
 Text string `json:"text"`
 Truncated bool `json:"truncated"`
 Binary bool `json:"binary"`
 Offset int64 `json:"offset"`
 NextOffset int64 `json:"nextOffset"`
}
func (c *Client) Preview(ctx context.Context,id,filename string)(FilePreview,error){
 return c.PreviewPage(ctx,id,filename,0)
}
func (c *Client) PreviewPage(ctx context.Context,id,filename string,offset int64)(FilePreview,error){
 if offset<0 {return FilePreview{},fmt.Errorf("invalid preview offset")}
 b:=previewBuffer{skip:offset}
 err:=c.DumpPath(ctx,id,filename,&b)
 if err!=nil && !b.truncated {return FilePreview{},err}
 data:=b.Bytes()
 more:=b.truncated || len(data)>previewPageSize
 if more {
  data=data[:previewPageSize]
  for i:=0;i<3 && len(data)>0 && !utf8.Valid(data);i++ {data=data[:len(data)-1]}
 }
 if !utf8.Valid(data)||bytes.ContainsRune(data,0) {return FilePreview{Binary:true,Offset:offset},nil}
 return FilePreview{Text:string(data),Truncated:more,Offset:offset,NextOffset:offset+int64(len(data))},nil
}

type SnapshotChange struct {
 Path string `json:"path"`
 Modifier string `json:"modifier"`
}
type SnapshotDiff struct {
 Changes []SnapshotChange `json:"changes"`
 Added int `json:"added"`
 Removed int `json:"removed"`
 Modified int `json:"modified"`
 More bool `json:"more"`
}
func (c *Client) Diff(ctx context.Context,oldID,newID string)(SnapshotDiff,error){
 result:=SnapshotDiff{Changes:[]SnapshotChange{}}
 if !validSnapshotID(oldID)||!validSnapshotID(newID){return result,fmt.Errorf("invalid snapshot comparison")}
 err:=c.scanJSON(ctx,[]string{"diff","--json",oldID,newID},func(line []byte)error{
  var change SnapshotChange
  if err:=json.Unmarshal(line,&change);err!=nil{return err}
  if change.Path==""||change.Modifier==""{return nil}
  switch change.Modifier {case "+":result.Added++;case "-":result.Removed++;default:result.Modified++}
  if len(result.Changes)<2000 {result.Changes=append(result.Changes,change)}else{result.More=true}
  return nil
 })
 return result,err
}

func(c *Client) SnapshotStats(ctx context.Context,id string)(Stats,error){
 if !validSnapshotID(id){return Stats{},fmt.Errorf("invalid snapshot ID")}
 output,err:=c.run(ctx,"stats","--mode","restore-size","--json",id)
 if err!=nil{return Stats{},err}
 var stats Stats
 err=json.Unmarshal(output,&stats)
 return stats,err
}
