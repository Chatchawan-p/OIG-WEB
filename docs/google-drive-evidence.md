# Keeping evidence images on Google Drive

New penalty evidence and uploaded announcement images can be stored in one Google Drive folder instead of the server disk. This is optional: leave the four `GOOGLE_DRIVE_*` settings empty and the disk is used.

## How it works

- The API uploads each image into the folder you choose. It adds no sharing and creates no link of its own.
- **An uploaded file takes the folder's sharing.** Everyone who can open the folder in Drive can open the images there, without the system's permission check; if the folder is "Anyone with the link", so are the images. The system cannot override this.
- In the system, people open an image through `/api/v1/evidence/:id`, which checks the `evidence:read` permission first. That check protects the system's route only, not Drive itself.
- Images saved before this was switched on stay on the disk and keep working, so keep the persistent disk attached on Render.
- Credentials are an OAuth **refresh token** of a Google account that owns the folder or can edit it. A service account does not work for a personal Drive (it has no storage quota of its own).

## One-time setup (done by the folder's owner, about 10 minutes)

1. In [Google Cloud Console](https://console.cloud.google.com/) create a project, then turn on **Google Drive API** (APIs & Services > Library).
2. **Google Auth Platform**: create the configuration (app name, your email, audience **External**). Do not upload a logo (it forces Google's app verification). On **Branding** set the application home page to the system's address (for example `https://oig-web.onrender.com/`), the privacy policy link to its `/privacy` page (a public page the system serves), and add the system's host name (for example `oig-web.onrender.com`, not `onrender.com`) under **Authorized domains**. Then on **Audience** press **Publish app** so the status is "In production". If it stays in "Testing", Google expires the token after 7 days and uploads will stop. An "unverified app" warning on your own account is expected and fine.
3. **Credentials > Create credentials > OAuth client ID**, type *Web application*, and add this authorized redirect URI: `https://developers.google.com/oauthplayground`. Copy the client ID and client secret.
4. Open [OAuth 2.0 Playground](https://developers.google.com/oauthplayground), click the gear, tick **Use your own OAuth credentials** and paste the client ID and secret. In step 1 enter the scope `https://www.googleapis.com/auth/drive` (the narrower `drive.file` scope cannot see a folder that already exists), authorize with that account, then in step 2 press **Exchange authorization code for tokens** and copy the **refresh token**.
5. Use a folder dedicated to this system, not one already shared for other purposes. In **Share**, set general access to **Restricted** and list only people who may see evidence. Open the folder in Drive. The folder ID is the last part of its address (`https://drive.google.com/drive/folders/<FOLDER_ID>`).
6. In the Render dashboard (Environment), set:

| Variable | Value |
| --- | --- |
| `GOOGLE_DRIVE_FOLDER_ID` | the folder ID |
| `GOOGLE_DRIVE_CLIENT_ID` | the OAuth client ID |
| `GOOGLE_DRIVE_CLIENT_SECRET` | the OAuth client secret |
| `GOOGLE_DRIVE_REFRESH_TOKEN` | the refresh token |

Set all four or none: the API refuses to start with only some of them. These values are secrets; never put them in the repository, in chat or in a screenshot.

## Checking it

After the deploy, the startup log shows `evidence storage backend=google-drive`. If it instead shows `google drive evidence storage is not reachable`, the folder ID, the token or the scope is wrong and uploads will fail until it is fixed (the API keeps running). The startup check only reads the folder, so it does not prove the account may add files. Record a test penalty with two images and confirm that two new files appear in the folder and that both open from the member's history.

## Things to know

- Anyone with access to the folder or to its owner's Drive account can see the files. Review the folder's sharing from time to time and protect the accounts (use two-step verification).
- Changing `GOOGLE_DRIVE_FOLDER_ID` affects new uploads only. Earlier files are still read from where they are, as long as the token account can open them.
- Revoking the token, deleting the folder or exceeding the account's Drive storage makes new uploads fail; existing penalties are unaffected until their files are removed.
- Old images are not copied to Drive. If that is needed later it is a separate one-off job.
