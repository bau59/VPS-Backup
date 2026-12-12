package appservice

import (
 "context"
 "fmt"
 "os"
 "path"
 "path/filepath"
 "strings"
 "time"

 "github.com/bau59/vps-backup/internal/restic"
 "github.com/wailsapp/wails/v3/pkg/application"
)

const snapshotValidationCacheTTL = 30 * time.Second
const snapshotValidationCacheLimit = 512

func (s *AppService) snapshotValidationCached(key string, now time.Time) bool {
 s.snapshotValidationMu.Lock()
 defer s.snapshotValidationMu.Unlock()
 expiresAt,ok:=s.snapshotValidationCache[key]
 if !ok { return false }
 if !now.Before(expiresAt) {
  delete(s.snapshotValidationCache,key)
  return false
 }
 return true
}

func (s *AppService) rememberSnapshotValidation(key string, now time.Time) {
 s.snapshotValidationMu.Lock()
 defer s.snapshotValidationMu.Unlock()
 if s.snapshotValidationCache==nil { s.snapshotValidationCache=make(map[string]time.Time) }
 if len(s.snapshotValidationCache)>=snapshotValidationCacheLimit {
  for cacheKey,expiresAt:=range s.snapshotValidationCache {
   if !now.Before(expiresAt) { delete(s.snapshotValidationCache,cacheKey) }
  }
  if len(s.snapshotValidationCache)>=snapshotValidationCacheLimit {
   oldestKey:=""
   var oldestExpiry time.Time
   for cacheKey,expiresAt:=range s.snapshotValidationCache {
    if oldestKey=="" || expiresAt.Before(oldestExpiry) { oldestKey,oldestExpiry=cacheKey,expiresAt }
   }
   delete(s.snapshotValidationCache,oldestKey)
  }
 }
 s.snapshotValidationCache[key]=now.Add(snapshotValidationCacheTTL)
}

// Require an exact snapshot ID belonging to the selected profile.
func (s *AppService) browserClient(ctx context.Context,profileID,snapshotID string)(*restic.Client,error){
 client,profile,err:=s.repositoryClient(profileID)
 if err!=nil{return nil,err}
 if !validManifestSnapshotID(snapshotID){return nil,fmt.Errorf("invalid snapshot ID")}
 cacheKey:=profile.ID+"\x00"+profile.StoragePath+"\x00"+snapshotID
 now:=time.Now()
 if s.snapshotValidationCached(cacheKey,now) { return client,nil }
 snapshots,err:=client.Snapshots(ctx)
 if err!=nil{return nil,err}
 for _,snapshot:=range snapshots{
  if snapshot.ID==snapshotID && containsTag(snapshot.Tags,"profile:"+profile.ID)&&!containsTag(snapshot.Tags,"kind:manifest"){
   s.rememberSnapshotValidation(cacheKey,time.Now())
   return client,nil
  }
 }
 return nil,fmt.Errorf("snapshot does not belong to selected profile")
}

func(s *AppService) BrowseSnapshot(profileID,snapshotID,directory,query string,offset int)(restic.SnapshotPage,error){
 ctx,cancel:=context.WithTimeout(context.Background(),2*time.Minute)
 defer cancel()
 client,err:=s.browserClient(ctx,profileID,snapshotID)
 if err!=nil{return restic.SnapshotPage{},err}
 return client.ListEntries(ctx,snapshotID,directory,query,offset)
}
func(s *AppService) PreviewSnapshotFile(profileID,snapshotID,filename string)(restic.FilePreview,error){
 ctx,cancel:=context.WithTimeout(context.Background(),time.Minute)
 defer cancel()
 client,err:=s.browserClient(ctx,profileID,snapshotID)
 if err!=nil{return restic.FilePreview{},err}
 return client.Preview(ctx,snapshotID,filename)
}
func(s *AppService) PreviewSnapshotFilePage(profileID,snapshotID,filename string,offset int64)(restic.FilePreview,error){
 ctx,cancel:=context.WithTimeout(context.Background(),2*time.Minute)
 defer cancel()
 client,err:=s.browserClient(ctx,profileID,snapshotID)
 if err!=nil{return restic.FilePreview{},err}
 return client.PreviewPage(ctx,snapshotID,filename,offset)
}
func(s *AppService) CompareSnapshots(profileID,oldID,newID string)(restic.SnapshotDiff,error){
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Minute)
 defer cancel()
 client,err:=s.browserClient(ctx,profileID,oldID)
 if err!=nil{return restic.SnapshotDiff{},err}
 if _,err:=s.browserClient(ctx,profileID,newID);err!=nil{return restic.SnapshotDiff{},err}
 return client.Diff(ctx,oldID,newID)
}
func(s *AppService) GetSnapshotStats(profileID,snapshotID string)(restic.Stats,error){
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Minute)
 defer cancel()
 client,err:=s.browserClient(ctx,profileID,snapshotID)
 if err!=nil{return restic.Stats{},err}
 return client.SnapshotStats(ctx,snapshotID)
}

// Export only to a user-selected local directory, without overwriting files.
// Directory export is an archive, not extraction of untrusted archive paths.
func(s *AppService) ExportSnapshotEntry(profileID,snapshotID,filename string,isDirectory bool)(string,error){
 ctx,cancel:=context.WithTimeout(context.Background(),2*time.Hour)
 defer cancel()
 client,err:=s.browserClient(ctx,profileID,snapshotID)
 if err!=nil{return "",err}
 if !strings.HasPrefix(filename,"/")||path.Clean(filename)!=filename||filename=="/"||strings.ContainsAny(filename,"\\\x00\r\n"){return "",fmt.Errorf("invalid export path")}
 name:=path.Base(filename)
 if isDirectory{name+=".tar"}
 directory,err:=application.Get().Dialog.OpenFile().SetTitle("Выберите папку для извлечения").CanChooseFiles(false).CanChooseDirectories(true).PromptForSingleSelection()
 if err!=nil||directory==""{return "",err}
 destination:=filepath.Join(directory,name)
 if filepath.Base(destination)!=name{return "",fmt.Errorf("invalid export filename")}
 out,err:=os.OpenFile(destination,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
 if err!=nil{return "",err}
 success:=false
 defer func(){_=out.Close();if !success{_=os.Remove(destination)}}()
 if isDirectory{err=client.DumpArchiveTo(ctx,snapshotID,filename,out)}else{err=client.DumpPath(ctx,snapshotID,filename,out)}
 if err!=nil{return "",err}
 if err:=out.Close();err!=nil{return "",err}
 success=true
 return destination,nil
}
